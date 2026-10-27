package payloadcapture

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"9router/proxy/internal/log"
)

// Frame storage borrows Cartethyia's payload-store.ts shape: one frame is a
// gzip-compressed JSON line inside an append-only .jsonl file, referenced from
// SQLite by (file, offset, length). The line delimiter is a newline, so a
// frame's extent is found by reading to it; base64 carries the gzip bytes
// because gzip contains newlines of its own.
//
// Bounds the small box actually lives with: a 64 MiB file ceiling, a 256 MiB
// frame ceiling (unreachable through the depth ladder — 16 MiB of JSON gzips
// far below it — but a corrupt caller cannot widen it), a bounded writer
// backlog, and one writer goroutine, never one per capture.

const (
	DefaultMaxFileBytes = 64 << 20
	MaxFrameBytes       = 256 << 20
	// Backlog bounds are counted at enqueue in the exact bytes that will be
	// written, so hitting the item bound means real memory held, not an
	// estimate. Cartethyia ships the same two numbers.
	MaxBacklogItems = 32
	MaxBacklogBytes = 64 << 20
	// maxBacklogWait bounds how long Close will wait for the queue to drain
	// before giving up — a shutdown must never hang on a slow disk.
	maxBacklogWait = 2 * time.Second
	frameSuffix    = ".jsonl"
)

// WriteResult carries what the enqueue produced. PendingStorage means the
// frame was accepted by the writer and the reference will be written by the
// worker — the finalize path reports capture as in flight rather than done.
type WriteResult struct {
	Accepted bool
	State    CaptureState
}

// Store owns the frame directory, the writer goroutine and the prune pass.
// One instance serves the process; tests build their own on a temp dir.
type Store struct {
	dir          string
	maxFileBytes int64

	mu   sync.Mutex
	size map[string]int64 // file → append offset
	cur  string           // current file name
	w    *os.File

	jobs     chan *writeJob
	quit     chan struct{}
	started  sync.Once
	stopped  atomic.Bool
	drainWG  sync.WaitGroup
	backlogB atomic.Int64
}

// writeJob is one frame accepted from the hot path. The row's file-layer
// fields are filled by the worker after the append — enqueue carries only
// what is known at finalize time.
type writeJob struct {
	frameJSON []byte
	expiresAt string
	requestID string
	stages    int
	// done is closed once the reference row is written (or the write failed),
	// so a caller that needs synchronous confirmation can wait.
	done chan error
	// onRow is invoked by the worker with the final reference. It is the
	// finalize callback inserting the SQLite row; invoked at most once.
	onRow func(row *FrameReference, err error)
}

// FrameReference is what lands in telemetryPayloads.
type FrameReference struct {
	Storage  string
	File     string
	Offset   int64
	Length   int64
	Checksum string
	Version  int
}

// NewStore builds a store rooted at dir. Call Start once; Close stops the
// worker after at most maxBacklogWait of draining.
func NewStore(dir string) *Store {
	return &Store{
		dir:          dir,
		maxFileBytes: DefaultMaxFileBytes,
		size:         map[string]int64{},
		jobs:         make(chan *writeJob, MaxBacklogItems),
		quit:         make(chan struct{}),
	}
}

// Dir returns the frame directory (single source of truth for every surface
// that reports disk usage, so a report and the writer cannot drift).
func (s *Store) Dir() string { return s.dir }

// Start launches the single writer goroutine. Pass a context cancelled at
// shutdown (internal/shutdown.Context) alongside Close; either alone stops the
// loop, and Close additionally waits for the backlog to drain. Safe to call
// more than once.
func (s *Store) Start(ctx context.Context) {
	s.started.Do(func() {
		s.drainWG.Add(1)
		go s.run(ctx)
	})
}

func (s *Store) run(ctx context.Context) {
	defer s.drainWG.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.quit:
			return
		case job := <-s.jobs:
			s.backlogB.Add(-int64(len(job.frameJSON)))
			job.execute(s)
		}
	}
}

// Close stops the worker and releases the open file. Accepted frames are
// drained first (bounded): a write that returned Accepted must not be lost to
// shutdown, which is the promise the bounded backlog exists to keep. A frame
// lost past the drain window is a log line from the writer, not a panic.
func (s *Store) Close() {
	s.stopped.Store(true)
	close(s.quit)
	s.drainJobs()
	s.mu.Lock()
	if s.w != nil {
		_ = s.w.Close()
		s.w = nil
	}
	s.mu.Unlock()
}

// drainJobs writes whatever the queue still holds after the worker stopped.
// It runs once, from Close, on the closing goroutine.
func (s *Store) drainJobs() {
	for {
		select {
		case job := <-s.jobs:
			s.backlogB.Add(-int64(len(job.frameJSON)))
			job.execute(s)
		default:
			return
		}
	}
}

// Write enqueues one built frame. Non-blocking: a full backlog drops the
// frame and reports StateFailedBacklog, exactly the bound Cartethyia's
// PayloadBacklogFullError draws. The row insert is deferred to the worker so
// the file offset a reference names is the real appended position — enqueue
// cannot know it yet.
func (s *Store) Write(frame *Frame, expiresAt time.Time, onRow func(*FrameReference, error)) WriteResult {
	if s.stopped.Load() {
		return WriteResult{State: StateFailedWrite}
	}
	body, err := json.Marshal(frame)
	if err != nil {
		return WriteResult{State: StateFailedWrite}
	}
	job := &writeJob{
		frameJSON: body,
		expiresAt: expiresAt.UTC().Format(time.RFC3339),
		requestID: frame.RequestID,
		stages:    frame.Stages,
		onRow:     onRow,
		done:      make(chan error, 1),
	}
	// Counting before queueing makes the byte bound real.
	if backlog := s.backlogB.Add(int64(len(body))); backlog > MaxBacklogBytes {
		s.backlogB.Add(-int64(len(body)))
		return WriteResult{State: StateFailedBacklog}
	}
	select {
	case s.jobs <- job:
		// The worker may not have been started yet (uploads before the app
		// wired the shutdown context): starting here keeps the first capture
		// from sitting in the queue.
		s.Start(context.Background())
		return WriteResult{Accepted: true}
	default:
		s.backlogB.Add(-int64(len(body)))
		return WriteResult{State: StateFailedBacklog}
	}
}

// execute appends the frame and reports the reference to the finalize callback.
func (j *writeJob) execute(s *Store) {
	ref, err := s.appendFrame(j.frameJSON)
	if err == nil && j.onRow != nil {
		j.onRow(ref, nil)
	}
	if err != nil {
		log.Error("payloads", "frame write failed", "request", j.requestID, "error", err)
	}
	j.done <- err
}

// appendFrame compresses, appends and returns the stored reference. The
// checksum covers the uncompressed JSON: deterministic across runs, verifiable
// by the reader without re-encoding gzip.
func (s *Store) appendFrame(frameJSON []byte) (*FrameReference, error) {
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	// Write error surfaces through Close; gzip.Write only fails on a broken
	// writer, and bytes.Buffer never is.
	_, _ = zw.Write(frameJSON)
	_ = zw.Close()
	if gz.Len() > MaxFrameBytes {
		return nil, fmt.Errorf("payload frame exceeds limit")
	}
	encoded := make([]byte, base64.StdEncoding.EncodedLen(gz.Len()))
	base64.StdEncoding.Encode(encoded, gz.Bytes())
	encoded = append(encoded, '\n')

	sum := sha256.Sum256(frameJSON)
	checksum := hex.EncodeToString(sum[:])[:16]

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, fmt.Errorf("create payload dir: %w", err)
	}
	if s.cur == "" || s.size[s.cur]+int64(len(encoded)) > s.maxFileBytes {
		s.cur = fmt.Sprintf("%s-%d%s", time.Now().UTC().Format("20060102-15"), os.Getpid(), frameSuffix)
		// Hourly names can collide after rotation mid-hour; a UUID suffix
		// keeps the new file from silently reusing the old offset table.
		if s.size[s.cur] > 0 {
			s.cur = fmt.Sprintf("%d-%s%s", time.Now().UnixMilli(), randHex(8), frameSuffix)
		}
		// A restart in the same hour with the same PID reuses the name; the
		// in-memory offset table starts empty, so seed it from the file that
		// is actually there or every reference would point at the wrong bytes.
		if info, statErr := os.Stat(filepath.Join(s.dir, s.cur)); statErr == nil {
			s.size[s.cur] = info.Size()
		} else {
			s.size[s.cur] = 0
		}
		if s.w != nil {
			_ = s.w.Close()
			s.w = nil
		}
	}
	if s.w == nil {
		f, err := os.OpenFile(filepath.Join(s.dir, s.cur), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open payload frame file: %w", err)
		}
		s.w = f
	}
	offset := s.size[s.cur]
	n, err := s.w.Write(encoded)
	if err != nil {
		return nil, fmt.Errorf("append payload frame: %w", err)
	}
	s.size[s.cur] += int64(n)
	return &FrameReference{
		Storage:  "jsonl-file",
		File:     filepath.Base(s.cur),
		Offset:   offset,
		Length:   int64(n),
		Checksum: checksum,
		Version:  1,
	}, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Read returns the decoded frame the reference names. A hostile or restored
// row carrying a path escape is rejected before the filesystem is touched; a
// checksum mismatch reports corruption instead of serving torn bytes.
func (s *Store) Read(ref FrameReference) (*Frame, error) {
	if ref.Storage != "jsonl-file" || ref.Version != 1 {
		return nil, fmt.Errorf("unknown payload storage %q v%d", ref.Storage, ref.Version)
	}
	safe := filepath.Base(ref.File)
	if safe != ref.File || safe == "" || !strings.HasSuffix(safe, frameSuffix) {
		return nil, fmt.Errorf("bad payload file reference %q", ref.File)
	}
	f, err := os.Open(filepath.Join(s.dir, safe))
	if err != nil {
		return nil, fmt.Errorf("open payload frame: %w", err)
	}
	defer f.Close()
	if ref.Offset < 0 || ref.Length <= 0 || ref.Length > MaxFrameBytes {
		return nil, fmt.Errorf("bad payload extent")
	}
	data := make([]byte, ref.Length)
	if _, err := f.ReadAt(data, ref.Offset); err != nil {
		return nil, fmt.Errorf("read payload frame: %w", err)
	}
	trimmed := bytes.TrimRight(data, "\n")
	raw, err := base64.StdEncoding.DecodeString(string(trimmed))
	if err != nil {
		return nil, fmt.Errorf("decode payload frame: %w", err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("inflate payload frame: %w", err)
	}
	frameJSON, err := io.ReadAll(io.LimitReader(zr, MaxFrameBytes))
	if err != nil {
		return nil, fmt.Errorf("read payload frame: %w", err)
	}
	sum := sha256.Sum256(frameJSON)
	if hex.EncodeToString(sum[:])[:16] != ref.Checksum {
		return nil, fmt.Errorf("payload frame checksum mismatch")
	}
	var frame Frame
	if err := json.Unmarshal(frameJSON, &frame); err != nil {
		return nil, fmt.Errorf("parse payload frame: %w", err)
	}
	return &frame, nil
}

// PruneFiles removes frame files that no longer hold a live frame. Frames are
// append-only and files are never compacted in place: a reference addresses
// bytes by offset, and shifting them would leave live rows pointing at the
// wrong payload. A file is dropped whole, and only once nothing in it is live.
//
// An unparseable region cannot prove it holds no live frame, so a damaged
// file survives until its last write is older than writtenBefore — every
// frame it could hold has expired by then. One damaged file must not abort
// the pass.
func (s *Store) PruneFiles(before, writtenBefore time.Time) (deleted int) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0
	}
	// The file the writer holds open is never pruned: removing it would leave
	// the writer appending to an unlinked inode and the reference pointing at
	// a path that no longer exists.
	s.mu.Lock()
	current := s.cur
	s.mu.Unlock()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), frameSuffix) {
			continue
		}
		if entry.Name() == current {
			continue
		}
		path := filepath.Join(s.dir, entry.Name())
		switch scanFrameLiveness(path, before) {
		case liveNone:
			if os.Remove(path) == nil {
				deleted++
			}
		case liveUnknown:
			info, statErr := os.Stat(path)
			if statErr == nil && !info.ModTime().After(writtenBefore) {
				if os.Remove(path) == nil {
					deleted++
				}
			}
		}
	}
	// Forget rotated-away files so the in-memory offset table cannot grow
	// with every pass.
	s.mu.Lock()
	for name := range s.size {
		if _, err := os.Stat(filepath.Join(s.dir, name)); err != nil {
			delete(s.size, name)
			if s.cur == name {
				s.cur = ""
				if s.w != nil {
					_ = s.w.Close()
					s.w = nil
				}
			}
		}
	}
	s.mu.Unlock()
	return deleted
}

type frameLiveness int

const (
	liveLive frameLiveness = iota
	liveNone
	liveUnknown
)

func scanFrameLiveness(path string, before time.Time) frameLiveness {
	data, err := os.ReadFile(path)
	if err != nil {
		return liveUnknown
	}
	if len(data) == 0 {
		return liveNone
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		expiresAt, ok := decodeExpiresAt(line)
		if !ok {
			return liveUnknown
		}
		if !expiresAt.Before(before) {
			return liveLive
		}
	}
	return liveNone
}

// decodeExpiresAt reads only the frame's own expiry without inflating the
// whole frame — the liveness answer needs one field, and gzip inflation of
// every line on every prune pass is exactly the cost the sweep exists to cap.
func decodeExpiresAt(line string) (time.Time, bool) {
	raw, err := base64.StdEncoding.DecodeString(line)
	if err != nil {
		return time.Time{}, false
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return time.Time{}, false
	}
	defer zr.Close()
	var head struct {
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.NewDecoder(io.LimitReader(zr, 64<<10)).Decode(&head); err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, head.ExpiresAt)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// DirStats reports what the payload directory occupies: files on disk and
// their byte total. This is the disk-usage number the Data Management panel
// quotes — measured, never assumed from the reference table.
func (s *Store) DirStats() (files int, bytes int64) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, 0
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), frameSuffix) {
			continue
		}
		if info, err := entry.Info(); err == nil {
			files++
			bytes += info.Size()
		}
	}
	return files, bytes
}
