package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// telemetryPayloads borrows its schema conventions from guardrail_logs: the
// table is created beside the queries that serve it, timestamps are UTC
// RFC3339 strings (lexicographic order == chronological order), and the id is
// a UUID generated at write time.
//
// The row is a *reference*, never the body: a captured payload frame is a
// gzip+base64 line appended to a file under the payload directory, and these
// columns address those bytes (file, offset, length). The bodies therefore
// never touch SQLite — the table stays small enough that a prune is one
// indexed seek per expired row.

const telemetryPayloadColumns = `id, request_id, captured_at, expires_at, storage, file, offset, length, checksum, version, stages`

// TelemetryPayloadRow is one stored payload reference. Stage bits: 1 request,
// 2 provider request, 4 provider response, 8 client response — the same
// bitmask the Cartethyia reference dashboard renders as capture icons.
type TelemetryPayloadRow struct {
	ID         string `json:"id"`
	RequestID  string `json:"requestId"`
	CapturedAt string `json:"capturedAt"`
	ExpiresAt  string `json:"expiresAt"`
	Storage    string `json:"storage"`
	File       string `json:"file"`
	Offset     int64  `json:"offset"`
	Length     int64  `json:"length"`
	Checksum   string `json:"checksum"`
	Version    int    `json:"version"`
	Stages     int    `json:"stages"`
}

// EnsureTelemetryPayloads creates the telemetryPayloads reference table and
// its indexes if absent. Called once at boot beside EnsureUpstreamLeases;
// idempotent, so tests may call it per fixture.
func EnsureTelemetryPayloads(database *sql.DB) error {
	if database == nil {
		return fmt.Errorf("telemetryPayloads: nil db")
	}
	if _, err := database.Exec(`CREATE TABLE IF NOT EXISTS telemetryPayloads (
		id TEXT PRIMARY KEY,
		request_id TEXT NOT NULL,
		captured_at TEXT NOT NULL,
		expires_at TEXT NOT NULL,
		storage TEXT NOT NULL,
		file TEXT NOT NULL,
		offset INTEGER NOT NULL,
		length INTEGER NOT NULL,
		checksum TEXT NOT NULL,
		version INTEGER NOT NULL,
		stages INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("telemetryPayloads: create table: %w", err)
	}
	_, err := database.Exec(`CREATE INDEX IF NOT EXISTS idx_telemetryPayloads_request ON telemetryPayloads(request_id, captured_at DESC)`)
	if err != nil {
		return fmt.Errorf("telemetryPayloads: create request index: %w", err)
	}
	_, err = database.Exec(`CREATE INDEX IF NOT EXISTS idx_telemetryPayloads_expires ON telemetryPayloads(expires_at)`)
	if err != nil {
		return fmt.Errorf("telemetryPayloads: create expires index: %w", err)
	}
	return nil
}

// InsertTelemetryPayload stores one frame reference. The id is generated here
// when missing so the caller can hold it from enqueue time; captured_at and
// expires_at are passed in because the frame's retention window is decided
// when capture happens, not when the writer drains.
func (r *Repo) InsertTelemetryPayload(row *TelemetryPayloadRow) error {
	if row == nil {
		return fmt.Errorf("insert telemetry payload: nil row")
	}
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	_, err := r.db.Exec(
		`INSERT OR IGNORE INTO telemetryPayloads
		 (id, request_id, captured_at, expires_at, storage, file, offset, length, checksum, version, stages)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		row.ID, row.RequestID, row.CapturedAt, row.ExpiresAt, row.Storage,
		row.File, row.Offset, row.Length, row.Checksum, row.Version, row.Stages,
	)
	if err != nil {
		return fmt.Errorf("insert telemetry payload %s: %w", row.ID, err)
	}
	return nil
}

// GetLatestTelemetryPayloadByRequest returns the newest unexpired payload
// reference for one request, or nil when none exists. The drawer may poll
// while the writer is still draining, so "nothing yet" is a normal answer.
func (r *Repo) GetLatestTelemetryPayloadByRequest(ctx context.Context, requestID string) (*TelemetryPayloadRow, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	row := r.db.QueryRowContext(ctx,
		`SELECT `+telemetryPayloadColumns+` FROM telemetryPayloads
		 WHERE request_id = ? AND expires_at > ?
		 ORDER BY captured_at DESC, id DESC LIMIT 1`,
		requestID, now,
	)
	var p TelemetryPayloadRow
	err := row.Scan(&p.ID, &p.RequestID, &p.CapturedAt, &p.ExpiresAt, &p.Storage,
		&p.File, &p.Offset, &p.Length, &p.Checksum, &p.Version, &p.Stages)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get telemetry payload for request %s: %w", requestID, err)
	}
	return &p, nil
}

// DeleteExpiredTelemetryPayloads removes up to maxRows expired references and
// returns their ids plus the (file, length) pairs whose bytes they accounted
// for. Rows are deleted before the caller removes frame bytes, so a crash
// between the two leaks disk to the next sweep rather than leaving the drawer
// a reference to bytes that are gone.
func (r *Repo) DeleteExpiredTelemetryPayloads(ctx context.Context, maxRows int) ([]TelemetryPayloadRow, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+telemetryPayloadColumns+` FROM telemetryPayloads WHERE expires_at <= ? LIMIT ?`,
		now, maxRows,
	)
	if err != nil {
		return nil, fmt.Errorf("list expired telemetry payloads: %w", err)
	}
	defer rows.Close()

	var expired []TelemetryPayloadRow
	for rows.Next() {
		var p TelemetryPayloadRow
		if err := rows.Scan(&p.ID, &p.RequestID, &p.CapturedAt, &p.ExpiresAt, &p.Storage,
			&p.File, &p.Offset, &p.Length, &p.Checksum, &p.Version, &p.Stages); err != nil {
			return nil, fmt.Errorf("scan expired telemetry payload: %w", err)
		}
		expired = append(expired, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list expired telemetry payloads: %w", err)
	}
	if len(expired) == 0 {
		return nil, nil
	}

	for _, p := range expired {
		if _, err := r.db.ExecContext(ctx, `DELETE FROM telemetryPayloads WHERE id = ?`, p.ID); err != nil {
			return nil, fmt.Errorf("delete expired telemetry payload %s: %w", p.ID, err)
		}
	}
	return expired, nil
}

// CountTelemetryPayloads reports how many references are live and how many
// frame bytes they point at. The bytes are the reference lengths — the frames
// are stored gzip-compressed, so this is compressed size, which is what disk
// usage means here.
func (r *Repo) CountTelemetryPayloads(ctx context.Context) (count int64, bytes int64, err error) {
	err = r.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(length), 0) FROM telemetryPayloads WHERE expires_at > ?`,
		time.Now().UTC().Format(time.RFC3339),
	).Scan(&count, &bytes)
	if err != nil {
		return 0, 0, fmt.Errorf("count telemetry payloads: %w", err)
	}
	return count, bytes, nil
}

// PruneTelemetryPayloadsByAge deletes every expired reference. Used by the
// retention loop and the reclaim action; the frame files themselves are
// reclaimed by the payload store's filesystem sweep, which only drops a file
// once no live reference can point into it.
func (r *Repo) PruneTelemetryPayloadsByAge(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM telemetryPayloads WHERE expires_at <= ?`,
		time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		return 0, fmt.Errorf("prune telemetry payloads: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("prune telemetry payloads: %w", err)
	}
	return n, nil
}
