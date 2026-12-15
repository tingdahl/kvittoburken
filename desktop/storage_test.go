//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
	"testing/fstest"

	"bokforing/app"
	"bokforing/companies"
)

func TestParseXDGDocumentsDir(t *testing.T) {
	home := "/home/alice"
	cases := []struct {
		name string
		data string
		want string
	}{
		{
			name: "quoted $HOME/Dokument with comments",
			data: "# Comment\n\nXDG_DESKTOP_DIR=\"$HOME/Desktop\"\nXDG_DOCUMENTS_DIR=\"$HOME/Dokument\"\n",
			want: "/home/alice/Dokument",
		},
		{
			name: "unquoted absolute path",
			data: "XDG_DOCUMENTS_DIR=/mnt/data/Docs\n",
			want: "/mnt/data/Docs",
		},
		{
			name: "missing key",
			data: "XDG_DOWNLOAD_DIR=\"$HOME/Downloads\"\n",
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseXDGDocumentsDir([]byte(tc.data), home); got != tc.want {
				t.Fatalf("parseXDGDocumentsDir() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveDocumentsDir(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("SNAP_REAL_HOME", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))

	if goruntime.GOOS == "darwin" {
		t.Setenv("XDG_DOCUMENTS_DIR", "")
		got, err := resolveDocumentsDir()
		if err != nil {
			t.Fatalf("resolveDocumentsDir failed: %v", err)
		}
		want := filepath.Join(tmpHome, "Documents")
		if got != want {
			t.Fatalf("resolveDocumentsDir() = %q, want %q", got, want)
		}
		return
	}

	t.Setenv("XDG_DOCUMENTS_DIR", "/custom/docs")
	got, err := resolveDocumentsDir()
	if err != nil {
		t.Fatalf("resolveDocumentsDir failed: %v", err)
	}
	if got != "/custom/docs" {
		t.Fatalf("resolveDocumentsDir() = %q, want /custom/docs", got)
	}

	t.Setenv("XDG_DOCUMENTS_DIR", "")
	got, err = resolveDocumentsDir()
	if err != nil {
		t.Fatalf("resolveDocumentsDir fallback failed: %v", err)
	}
	want := filepath.Join(tmpHome, "Documents")
	if got != want {
		t.Fatalf("resolveDocumentsDir() fallback = %q, want %q", got, want)
	}

	cfgDir := filepath.Join(tmpHome, ".config")
	if err := os.MkdirAll(cfgDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "user-dirs.dirs"), []byte(`XDG_DOCUMENTS_DIR="$HOME/MinDokument"`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = resolveDocumentsDir()
	if err != nil {
		t.Fatalf("resolveDocumentsDir user-dirs failed: %v", err)
	}
	wantUserDir := filepath.Join(tmpHome, "MinDokument")
	if got != wantUserDir {
		t.Fatalf("resolveDocumentsDir() user-dirs = %q, want %q", got, wantUserDir)
	}
}

func TestInitDesktopStorageAndLocalHandler(t *testing.T) {
	tmpDir := t.TempDir()
	dbFile := filepath.Join(tmpDir, "Kvittoburken", "kvittoburken.db")

	dbPath, cleanup, err := initDesktopStorage(dbFile)
	if err != nil {
		t.Fatalf("initDesktopStorage failed: %v", err)
	}
	if dbPath != dbFile {
		t.Fatalf("dbPath = %q, want %q", dbPath, dbFile)
	}
	t.Cleanup(cleanup)

	handler, err := app.BuildHandler(app.Options{
		Mode:     app.ModeDesktopLocal,
		StaticFS: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
	})
	if err != nil {
		t.Fatalf("BuildHandler failed: %v", err)
	}

	// Verify capabilities report local mode without login/multi-user requirements
	capRec := httptest.NewRecorder()
	handler.ServeHTTP(capRec, httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil))
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/capabilities status=%d body=%s", capRec.Code, capRec.Body.String())
	}
	var caps struct {
		Mode         string `json:"mode"`
		MultiUser    bool   `json:"multi_user"`
		AuthRequired bool   `json:"auth_required"`
	}
	if err := json.NewDecoder(capRec.Body).Decode(&caps); err != nil {
		t.Fatal(err)
	}
	if caps.Mode != "local" || caps.MultiUser || caps.AuthRequired {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	// Verify creating and listing companies against the SQLite DB works
	compID, err := companies.CreateCompany(t.Context(), "Testbolag AB", "556000-0001", companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED)
	if err != nil {
		t.Fatalf("CreateCompany failed: %v", err)
	}
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/api/v1/companies", nil))
	if listRec.Code != http.StatusOK || !bytes.Contains(listRec.Body.Bytes(), []byte("Testbolag AB")) {
		t.Fatalf("GET /api/v1/companies failed: code=%d compID=%d", listRec.Code, compID)
	}
}
