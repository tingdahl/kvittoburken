//go:build !windows && !darwin && (!linux || !cgo)

package main

import (
	"context"
	"fmt"
	"log/slog"
)

func runLauncherUI(ctx context.Context, _ launcherConfig) error {
	return waitForSignal(ctx)
}

func promptMissingDatabase(missingPath, _ string) (missingDBAction, string, error) {
	return missingDBActionQuit, "", fmt.Errorf("configured database %q does not exist", missingPath)
}

func showStartupError(msg string) {
	slog.Error("Startup database error", "error", msg)
}
