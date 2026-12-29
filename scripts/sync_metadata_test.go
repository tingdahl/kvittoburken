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
  "summary": "Bokföring med öppen källkod för företag med få transaktioner",
  "tagline": "Bokföringsprogram med öppen källkod för svensk bokföring.",
  "deployment_modes": [
    {"title": "Lokal", "description": "enskild fil"}
  ],
  "features_summary": "BAS-kontoplan och SIE4.",
  "snap_description": "Första raden.\n\nAndra raden."
}`
	if err := os.WriteFile(filepath.Join(tmp, "metadata.json"), []byte(meta), 0644); err != nil {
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
	if len(changed) != 2 {
		t.Fatalf("expected 2 drifted files, got %v", changed)
	}

	changed, err = syncMetadata(tmp, false)
	if err != nil {
		t.Fatalf("syncMetadata(check=false) failed: %v", err)
	}
	if len(changed) != 2 {
		t.Fatalf("expected 2 updated files, got %v", changed)
	}

	changed, err = syncMetadata(tmp, true)
	if err != nil || len(changed) != 0 {
		t.Fatalf("expected clean check after sync, got changed=%v err=%v", changed, err)
	}

	snapBytes, _ := os.ReadFile(filepath.Join(tmp, "snap", "snapcraft.yaml"))
	if !strings.Contains(string(snapBytes), "Bokföring med öppen källkod") || !strings.Contains(string(snapBytes), "Första raden.") || !strings.Contains(string(snapBytes), "Andra raden.") {
		t.Fatalf("unexpected snapcraft.yaml content:\n%s", string(snapBytes))
	}

	desktopBytes, _ := os.ReadFile(filepath.Join(tmp, "snap", "gui", "kvittoburken.desktop"))
	if !strings.Contains(string(desktopBytes), "Name=Kvittoburken") || !strings.Contains(string(desktopBytes), "Comment=Bokföring med öppen källkod") {
		t.Fatalf("unexpected desktop entry content:\n%s", string(desktopBytes))
	}

	tooLong := strings.Replace(meta, "Bokföring med öppen källkod för företag med få transaktioner", strings.Repeat("a", maxSnapSummaryLen+1), 1)
	if err := os.WriteFile(filepath.Join(tmp, "metadata.json"), []byte(tooLong), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := syncMetadata(tmp, true); err == nil {
		t.Fatal("expected error for summary exceeding maxSnapSummaryLen")
	}
}
