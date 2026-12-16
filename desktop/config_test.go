package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopConfigLoadAndSave(t *testing.T) {
	homeDir := t.TempDir()
	cfgHome := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", cfgHome)

	// Missing config file returns empty struct with no error
	cfg, err := loadDesktopConfig()
	if err != nil {
		t.Fatalf("loadDesktopConfig missing failed: %v", err)
	}
	if cfg.DBPath != "" {
		t.Fatalf("expected empty DBPath on missing config, got %q", cfg.DBPath)
	}

	// Save and reload round-trip
	firstPath := filepath.Join(t.TempDir(), "Kvittoburken", "first.db")
	if err := saveDesktopConfig(desktopConfig{DBPath: firstPath}); err != nil {
		t.Fatalf("saveDesktopConfig(first) failed: %v", err)
	}
	loaded, err := loadDesktopConfig()
	if err != nil {
		t.Fatalf("loadDesktopConfig(first) failed: %v", err)
	}
	if loaded.DBPath != firstPath {
		t.Fatalf("loaded DBPath = %q, want %q", loaded.DBPath, firstPath)
	}

	// Overwrite existing config
	secondPath := filepath.Join(t.TempDir(), "CloudSync", "kvittoburken.db")
	if err := saveDesktopConfig(desktopConfig{DBPath: secondPath}); err != nil {
		t.Fatalf("saveDesktopConfig(second) failed: %v", err)
	}
	loaded2, err := loadDesktopConfig()
	if err != nil {
		t.Fatalf("loadDesktopConfig(second) failed: %v", err)
	}
	if loaded2.DBPath != secondPath {
		t.Fatalf("overwritten DBPath = %q, want %q", loaded2.DBPath, secondPath)
	}

	cfgPath, err := desktopConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfgPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("unexpected leftover temp file %s.tmp", cfgPath)
	}
}
