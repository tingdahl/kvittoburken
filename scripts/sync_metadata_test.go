//go:build ignore

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncAndCheck(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "snap", "gui"), 0755); err != nil {
		t.Fatal(err)
	}

	meta := `{
  "name": "Kvittoburken",
  "website": "https://kvittoburken.se",
  "summary": "Open-source bookkeeping for companies with relatively few transactions",
  "tagline": "Open-source Swedish bookkeeping software tailored for companies with relatively few transactions.",
  "deployment_modes": [
    {"title": "Local", "description": "single file"}
  ],
  "features_summary": "BAS-kontoplan and SIE4.",
  "snap_description": "Line one.\n\nLine two."
}`
	if err := os.WriteFile(filepath.Join(tmp, "metadata.json"), []byte(meta), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "README.md"), []byte(readmeBeginMarker+"\nold\n"+readmeEndMarker+"\n\nRest\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "snap", "snapcraft.yaml"), []byte("name: kvittoburken\n"+snapBeginMarker+"\nsummary: old\n"+snapEndMarker+"\ngrade: devel\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "snap", "gui", "kvittoburken.desktop"), []byte("[Desktop Entry]\nName=Old\nComment=Old\n"), 0644); err != nil {
		t.Fatal(err)
	}

	changed, err := syncMetadata(tmp, true)
	if err != nil {
		t.Fatalf("syncMetadata(check=true) failed: %v", err)
	}
	if len(changed) != 3 {
		t.Fatalf("expected 3 drifted files, got %v", changed)
	}

	changed, err = syncMetadata(tmp, false)
	if err != nil {
		t.Fatalf("syncMetadata(check=false) failed: %v", err)
	}
	if len(changed) != 3 {
		t.Fatalf("expected 3 updated files, got %v", changed)
	}

	changed, err = syncMetadata(tmp, true)
	if err != nil || len(changed) != 0 {
		t.Fatalf("expected clean check after sync, got changed=%v err=%v", changed, err)
	}

	readmeBytes, _ := os.ReadFile(filepath.Join(tmp, "README.md"))
	if !strings.Contains(string(readmeBytes), "Rest") || !strings.Contains(string(readmeBytes), "Local") {
		t.Fatalf("unexpected README content:\n%s", string(readmeBytes))
	}

	tooLong := strings.Replace(meta, "Open-source bookkeeping for companies with relatively few transactions", strings.Repeat("a", maxSnapSummaryLen+1), 1)
	if err := os.WriteFile(filepath.Join(tmp, "metadata.json"), []byte(tooLong), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := syncMetadata(tmp, true); err == nil {
		t.Fatal("expected error for summary exceeding maxSnapSummaryLen")
	}
}
