package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

const desktopMaintenanceInterval = time.Hour

// startDesktopMaintenance asynchronously runs maintenance immediately on startup and repeats
// every interval until the returned stop function is invoked or parent is canceled.
func startDesktopMaintenance(parent context.Context, interval time.Duration, run func(context.Context) error) func() {
	if interval <= 0 {
		interval = desktopMaintenanceInterval
	}

	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	wg.Add(1)

	go func() {
		defer wg.Done()

		exec := func() {
			if run == nil {
				return
			}
			if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				slog.Warn("Desktop background maintenance failed", "error", err)
			}
		}

		exec()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				exec()
			}
		}
	}()

	return func() {
		cancel()
		wg.Wait()
	}
}
