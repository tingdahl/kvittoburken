//go:build !windows && !darwin && (!linux || !cgo)

package main

import "context"

func runLauncherUI(ctx context.Context, _ launcherConfig) error {
	return waitForSignal(ctx)
}
