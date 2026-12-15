//go:build !windows

package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
)

func resolveDocumentsDir() (string, error) {
	home := strings.TrimSpace(os.Getenv("SNAP_REAL_HOME"))
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}

	if goruntime.GOOS == "darwin" {
		return filepath.Join(home, "Documents"), nil
	}

	if xdgDocs := strings.TrimSpace(os.Getenv("XDG_DOCUMENTS_DIR")); xdgDocs != "" {
		return xdgDocs, nil
	}

	cfgDir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if cfgDir == "" {
		cfgDir = filepath.Join(home, ".config")
	}
	if data, err := os.ReadFile(filepath.Join(cfgDir, "user-dirs.dirs")); err == nil {
		if docs := parseXDGDocumentsDir(data, home); docs != "" {
			return docs, nil
		}
	}

	return filepath.Join(home, "Documents"), nil
}

func parseXDGDocumentsDir(data []byte, home string) string {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		const prefix = "XDG_DOCUMENTS_DIR="
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(line, prefix))
		val = strings.Trim(val, `"'`)
		if val == "" {
			return ""
		}
		val = strings.ReplaceAll(val, "$HOME", home)
		return filepath.Clean(val)
	}
	return ""
}
