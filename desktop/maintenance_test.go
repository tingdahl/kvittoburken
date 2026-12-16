package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStartDesktopMaintenance(t *testing.T) {
	var runs atomic.Int32
	firstRunCh := make(chan struct{})
	var closeFirstOnce sync.Once

	stop := startDesktopMaintenance(context.Background(), 15*time.Millisecond, func(ctx context.Context) error {
		if runs.Add(1) == 1 {
			closeFirstOnce.Do(func() { close(firstRunCh) })
		}
		return nil
	})

	select {
	case <-firstRunCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for immediate startup maintenance run")
	}

	deadline := time.Now().Add(time.Second)
	for runs.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := runs.Load(); got < 3 {
		t.Fatalf("expected at least 3 periodic maintenance runs, got %d", got)
	}

	stop()
	countAtStop := runs.Load()
	time.Sleep(50 * time.Millisecond)
	if after := runs.Load(); after != countAtStop {
		t.Fatalf("maintenance kept running after stop(): before=%d after=%d", countAtStop, after)
	}
}
