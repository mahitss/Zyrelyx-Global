// Package reaper moves webhook events stuck in received into the DLQ.
package reaper

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"suturehook/gateway/internal/store"
)

// Store is the persistence the reaper needs.
type Store interface {
	ReapStaleReceived(ctx context.Context, staleSeconds int) ([]string, error)
	AppendAuditLog(ctx context.Context, in store.NewAudit) (int64, error)
}

// Worker periodically reaps stale received events until the context ends.
type Worker struct {
	Store    Store
	Interval time.Duration
	Stale    time.Duration
}

// Run checks immediately and then on Interval until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	w.reap(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.reap(ctx)
		}
	}
}

func (w *Worker) reap(ctx context.Context) {
	if w.Store == nil || ctx.Err() != nil {
		return
	}
	stale := int(w.Stale.Seconds())
	if stale <= 0 {
		stale = 120
	}
	ids, err := w.Store.ReapStaleReceived(ctx, stale)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("reaper: %v", err)
		}
		return
	}
	for _, id := range ids {
		meta, _ := json.Marshal(map[string]string{"error_reason": "reaped_stale_received"})
		if _, err := w.Store.AppendAuditLog(ctx, store.NewAudit{
			Actor: "reaper", Action: "event.reaped_dlq", ResourceType: "webhook_event", ResourceID: id, Metadata: meta,
		}); err != nil && ctx.Err() == nil {
			log.Printf("reaper audit event=%s: %v", id, err)
		}
	}
}
