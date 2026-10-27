package app

import (
	"context"
	"log"
	"time"

	"9router/proxy/internal/config"
	"9router/proxy/internal/db"
	"9router/proxy/internal/payloadcapture"
)

// startPayloadCapture installs the process payload store and the prune loop.
//
// The store itself is created unconditionally: a request that finds no store
// skips capture silently, but creating the store costs one directory slug and
// lets an operator flip capture on without a restart. Its writer exits with
// the shutdown context; Close waits (bounded) for the backlog to drain so a
// shutting-down gateway does not drop frames a request was just promised.
func startPayloadCapture(ctx context.Context, repo *db.Repo, cfg *config.Config) {
	if repo == nil || cfg == nil {
		return
	}
	if err := db.EnsureTelemetryPayloads(repo.RawDB()); err != nil {
		log.Printf("[PAYLOADS] table bootstrap failed (capture disabled this boot): %v", err)
		return
	}
	dataDir := config.ResolveDataDir()
	store := payloadcapture.NewStore(payloadcapture.ResolveDirectory(dataDir))
	store.Start(ctx)
	payloadcapture.SetDefault(store)
	go func() {
		<-ctx.Done()
		store.Close()
	}()

	go runPayloadPruneLoop(ctx, repo, store)
}

// runPayloadPruneLoop drops expired frame references and their file bytes.
//
// The cadence is deliberately faster than the six-hour retention loop: payload
// frames keep their own short TTL (an hour by default), and pruning them on a
// six-hour tick would let an hour's worth of disk turn into seven hours' worth
// on the small box this runs on. A quiet COUNT keeps the common tick —
// capture off, nothing expired — at one indexed seek and one stat walk that
// finds nothing.
func runPayloadPruneLoop(ctx context.Context, repo *db.Repo, store *payloadcapture.Store) {
	const (
		initialDelay = 2 * time.Minute
		interval     = 10 * time.Minute
		batchRows    = 500
		maxBatches   = 40 // bounded so one backlog pass cannot pin the loop
	)
	select {
	case <-ctx.Done():
		return
	case <-time.After(initialDelay):
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		runPayloadPrunePass(ctx, repo, store, batchRows, maxBatches)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runPayloadPrunePass(ctx context.Context, repo *db.Repo, store *payloadcapture.Store, batchRows, maxBatches int) {
	deletedFrames := 0
	for i := 0; i < maxBatches; i++ {
		expired, err := repo.DeleteExpiredTelemetryPayloads(ctx, batchRows)
		if err != nil {
			log.Printf("[PAYLOADS] expired-row read failed: %v", err)
			return
		}
		if len(expired) == 0 {
			break
		}
		deletedFrames += len(expired)
	}
	now := time.Now()
	deletedFiles := store.PruneFiles(now, now.Add(-payloadcapture.MaxRetention))
	if deletedFrames > 0 || deletedFiles > 0 {
		log.Printf("[PAYLOADS] pruned %d frame references and %d frame files", deletedFrames, deletedFiles)
	}
}
