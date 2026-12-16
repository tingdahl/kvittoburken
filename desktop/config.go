package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const desktopConfigFileName = "config.json"

type desktopConfig struct {
	DBPath string `json:"db_path,omitempty"`
}

func desktopConfigPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve user config directory: %w", err)
	}
	return filepath.Join(cfgDir, defaultAppDirName, desktopConfigFileName), nil
}

func loadDesktopConfig() (desktopConfig, error) {
	cfgPath, err := desktopConfigPath()
	if err != nil {
		return desktopConfig{}, err
	}
	data, err := os.ReadFile(cfgPath)
	if errors.Is(err, os.ErrNotExist) {
		return desktopConfig{}, nil
	}
	if err != nil {
		return desktopConfig{}, fmt.Errorf("failed to read desktop config %s: %w", cfgPath, err)
	}
	var cfg desktopConfig
	if len(data) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return desktopConfig{}, fmt.Errorf("failed to parse desktop config %s: %w", cfgPath, err)
	}
	return cfg, nil
}

func saveDesktopConfig(cfg desktopConfig) error {
	cfgPath, err := desktopConfigPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("failed to create desktop config directory %s: %w", dir, err)
	}
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode desktop config: %w", err)
	}
	encoded = append(encoded, '\n')

	tmpPath := cfgPath + ".tmp"
	if err := os.WriteFile(tmpPath, encoded, 0600); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to write desktop config %s: %w", cfgPath, err)
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to save desktop config %s: %w", cfgPath, err)
	}
	return nil
}
