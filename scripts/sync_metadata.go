//go:build ignore

// Command sync_metadata generates project descriptions in README.md,
// snap/snapcraft.yaml, and snap/gui/kvittoburken.desktop from metadata.json.
// Run via: go run scripts/sync_metadata.go [-check] [-root .]
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxSnapSummaryLen = 78

	readmeBeginMarker = "<!-- BEGIN:METADATA -->"
	readmeEndMarker   = "<!-- END:METADATA -->"

	snapBeginMarker = "# BEGIN:METADATA"
	snapEndMarker   = "# END:METADATA"
)

type deploymentMode struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

type projectMetadata struct {
	Name            string           `json:"name"`
	Website         string           `json:"website"`
	Summary         string           `json:"summary"`
	Tagline         string           `json:"tagline"`
	DeploymentModes []deploymentMode `json:"deployment_modes"`
	FeaturesSummary string           `json:"features_summary"`
	SnapDescription string           `json:"snap_description"`
}

func loadMetadata(rootDir string) (projectMetadata, error) {
	var m projectMetadata
	raw, err := os.ReadFile(filepath.Join(rootDir, "metadata.json"))
	if err != nil {
		return m, fmt.Errorf("failed to read metadata.json: %w", err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("failed to parse metadata.json: %w", err)
	}
	if strings.TrimSpace(m.Name) == "" {
		return m, errors.New("metadata.json: name is required")
	}
	if strings.TrimSpace(m.Summary) == "" {
		return m, errors.New("metadata.json: summary is required")
	}
	if len(m.Summary) > maxSnapSummaryLen {
		return m, fmt.Errorf("metadata.json: summary length %d exceeds %d chars", len(m.Summary), maxSnapSummaryLen)
	}
	if strings.TrimSpace(m.Tagline) == "" {
		return m, errors.New("metadata.json: tagline is required")
	}
	if strings.TrimSpace(m.SnapDescription) == "" {
		return m, errors.New("metadata.json: snap_description is required")
	}
	return m, nil
}

func renderReadmeSection(m projectMetadata) string {
	var b strings.Builder
	b.WriteString(readmeBeginMarker + "\n")
	fmt.Fprintf(&b, "# %s\n\n", m.Name)
	fmt.Fprintf(&b, "%s\n\n", m.Tagline)
	if len(m.DeploymentModes) > 0 {
		b.WriteString("Run it the way that fits you best:\n")
		for _, mode := range m.DeploymentModes {
			fmt.Fprintf(&b, "- **%s** — %s\n", mode.Title, mode.Description)
		}
		b.WriteString("\n")
	}
	if strings.TrimSpace(m.FeaturesSummary) != "" {
		fmt.Fprintf(&b, "%s\n", strings.TrimSpace(m.FeaturesSummary))
	}
	b.WriteString(readmeEndMarker)
	return b.String()
}

func renderSnapSection(m projectMetadata) string {
	var b strings.Builder
	b.WriteString(snapBeginMarker + "\n")
	fmt.Fprintf(&b, "summary: %s\n", m.Summary)
	b.WriteString("description: |\n")
	for _, line := range strings.Split(strings.TrimRight(m.SnapDescription, "\n"), "\n") {
		if line == "" {
			b.WriteString("\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteString(snapEndMarker)
	return b.String()
}

func replaceBetweenMarkers(content, beginMarker, endMarker, replacement string) (string, error) {
	startIdx := strings.Index(content, beginMarker)
	if startIdx < 0 {
		return "", fmt.Errorf("missing marker %q", beginMarker)
	}
	endIdx := strings.Index(content[startIdx:], endMarker)
	if endIdx < 0 {
		return "", fmt.Errorf("missing marker %q", endMarker)
	}
	endIdx += startIdx + len(endMarker)
	return content[:startIdx] + replacement + content[endIdx:], nil
}

func updateDesktopEntry(content string, m projectMetadata) string {
	lines := strings.Split(content, "\n")
	foundName := false
	foundComment := false
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "Name="):
			lines[i] = "Name=" + m.Name
			foundName = true
		case strings.HasPrefix(line, "Comment="):
			lines[i] = "Comment=" + m.Summary
			foundComment = true
		}
	}
	if !foundName {
		lines = append(lines, "Name="+m.Name)
	}
	if !foundComment {
		lines = append(lines, "Comment="+m.Summary)
	}
	return strings.Join(lines, "\n")
}

func syncMetadata(rootDir string, checkOnly bool) ([]string, error) {
	m, err := loadMetadata(rootDir)
	if err != nil {
		return nil, err
	}

	var changed []string
	apply := func(relPath string, transform func(string) (string, error)) error {
		fullPath := filepath.Join(rootDir, relPath)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", relPath, err)
		}
		updated, err := transform(string(raw))
		if err != nil {
			return fmt.Errorf("%s: %w", relPath, err)
		}
		if !bytes.Equal(raw, []byte(updated)) {
			changed = append(changed, relPath)
			if !checkOnly {
				if err := os.WriteFile(fullPath, []byte(updated), 0644); err != nil {
					return fmt.Errorf("failed to write %s: %w", relPath, err)
				}
			}
		}
		return nil
	}

	if err := apply("README.md", func(s string) (string, error) {
		return replaceBetweenMarkers(s, readmeBeginMarker, readmeEndMarker, renderReadmeSection(m))
	}); err != nil {
		return nil, err
	}

	if err := apply(filepath.Join("snap", "snapcraft.yaml"), func(s string) (string, error) {
		return replaceBetweenMarkers(s, snapBeginMarker, snapEndMarker, renderSnapSection(m))
	}); err != nil {
		return nil, err
	}

	if err := apply(filepath.Join("snap", "gui", "kvittoburken.desktop"), func(s string) (string, error) {
		return updateDesktopEntry(s, m), nil
	}); err != nil {
		return nil, err
	}

	return changed, nil
}

func main() {
	checkOnly := flag.Bool("check", false, "verify generated files are up to date without modifying them")
	rootDir := flag.String("root", ".", "repository root directory")
	flag.Parse()

	absRoot, err := filepath.Abs(*rootDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sync_metadata: invalid root %q: %v\n", *rootDir, err)
		os.Exit(1)
	}

	changed, err := syncMetadata(absRoot, *checkOnly)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sync_metadata: %v\n", err)
		os.Exit(1)
	}

	if *checkOnly && len(changed) > 0 {
		fmt.Fprintf(os.Stderr, "metadata is out of sync in: %s\nRun 'make sync-metadata' to update.\n", strings.Join(changed, ", "))
		os.Exit(1)
	}
}
