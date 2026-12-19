package reaper

import (
	"context"
	"sync"
	"testing"
	"time"

	"suturehook/gateway/internal/store"
)

func TestReaperMovesStaleEventsAndStops(t *testing.T) {
	fake := &fakeReaper{ids: []string{"event-1"}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		(&Worker{Store: fake, Interval: 20 * time.Millisecond, Stale: 120 * time.Second}).Run(ctx)
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if fake.auditCount() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("reaper did not stop")
	}
	if fake.auditCount() != 1 || fake.action() != "event.reaped_dlq" {
		t.Fatalf("audits = %d action = %s", fake.auditCount(), fake.action())
	}
}

type fakeReaper struct {
	mu     sync.Mutex
	ids    []string
	audits []store.NewAudit
}

func (f *fakeReaper) ReapStaleReceived(context.Context, int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := f.ids
	f.ids = nil
	return ids, nil
}

func (f *fakeReaper) AppendAuditLog(_ context.Context, in store.NewAudit) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.audits = append(f.audits, in)
	return int64(len(f.audits)), nil
}

func (f *fakeReaper) auditCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.audits)
}

func (f *fakeReaper) action() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.audits) == 0 {
		return ""
	}
	return f.audits[0].Action
}
