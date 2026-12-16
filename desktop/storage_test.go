//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"testing/fstest"

	"bokforing/app"
	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
	"github.com/tingdahl/goutils/storage/sqlite"
	"google.golang.org/protobuf/proto"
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

	mgr, err := newDesktopStorageManager(dbFile)
	if err != nil {
		t.Fatalf("newDesktopStorageManager failed: %v", err)
	}
	if mgr.Path() != dbFile {
		t.Fatalf("mgr.Path() = %q, want %q", mgr.Path(), dbFile)
	}
	t.Cleanup(mgr.Close)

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

func TestDesktopLocalFileUploadAndDownloadFlow(t *testing.T) {
	tmpDir := t.TempDir()
	dbFile := filepath.Join(tmpDir, "Kvittoburken", "kvittoburken.db")

	mgr, err := newDesktopStorageManager(dbFile)
	if err != nil {
		t.Fatalf("newDesktopStorageManager failed: %v", err)
	}
	t.Cleanup(mgr.Close)

	innerHandler, err := app.BuildHandler(app.Options{
		Mode:     app.ModeDesktopLocal,
		StaticFS: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
	})
	if err != nil {
		t.Fatalf("BuildHandler failed: %v", err)
	}

	token := "test-desktop-upload-token"
	origin := "http://127.0.0.1:18432"
	handler := wrapLocalSessionGate(token, origin, innerHandler)

	// 1. Authenticate via /_local/auth to obtain session cookie
	authRec := httptest.NewRecorder()
	handler.ServeHTTP(authRec, httptest.NewRequest(http.MethodGet, localAuthPath+"?token="+token, nil))
	if authRec.Code != http.StatusSeeOther {
		t.Fatalf("auth status = %d, want %d", authRec.Code, http.StatusSeeOther)
	}
	var sessionCookie *http.Cookie
	for _, c := range authRec.Result().Cookies() {
		if c.Name == localSessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing session cookie from auth response")
	}

	// 2. Create a company in local SQLite storage
	compID, err := companies.CreateCompany(t.Context(), "Skogsåkra", "556000-0002", companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	if err != nil {
		t.Fatalf("CreateCompany failed: %v", err)
	}

	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")

	// 3. Request file upload URL (registers file in catalog)
	reqProto := &files.RequestFileUploadRequestProto{
		Name:      "kvitto.pdf",
		SizeBytes: int64(len(pdfBytes)),
	}
	reqBody, err := proto.Marshal(reqProto)
	if err != nil {
		t.Fatal(err)
	}
	reqUpload := httptest.NewRequest(
		http.MethodPost,
		fmt.Sprintf("/api/v1/companies/%d/files/request-upload", compID),
		bytes.NewReader(reqBody),
	)
	reqUpload.AddCookie(sessionCookie)
	reqUpload.Header.Set("Origin", origin)
	reqUpload.Header.Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)

	uploadMetaRec := httptest.NewRecorder()
	handler.ServeHTTP(uploadMetaRec, reqUpload)
	if uploadMetaRec.Code != http.StatusOK {
		t.Fatalf("request-upload status=%d body=%s", uploadMetaRec.Code, uploadMetaRec.Body.String())
	}

	var uploadResp files.RequestFileUploadResponseProto
	if err := proto.Unmarshal(uploadMetaRec.Body.Bytes(), &uploadResp); err != nil {
		t.Fatalf("failed to unmarshal RequestFileUploadResponseProto: %v", err)
	}
	wantStorageURL := fmt.Sprintf("/_storage/companies/%d/files/1", compID)
	if uploadResp.UploadUrl != wantStorageURL || uploadResp.FileId != 1 {
		t.Fatalf("unexpected upload response: fileId=%d url=%q (want 1, %q)", uploadResp.FileId, uploadResp.UploadUrl, wantStorageURL)
	}

	// 3b. Confirm before raw bytes exist must fail with 409 Conflict
	confirmMissingReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/companies/%d/files/1/confirm", compID), nil)
	confirmMissingReq.AddCookie(sessionCookie)
	confirmMissingReq.Header.Set("Origin", origin)
	confirmMissingRec := httptest.NewRecorder()
	handler.ServeHTTP(confirmMissingRec, confirmMissingReq)
	if confirmMissingRec.Code != http.StatusConflict {
		t.Fatalf("confirm before PUT status=%d, want %d (%s)", confirmMissingRec.Code, http.StatusConflict, confirmMissingRec.Body.String())
	}

	// 4. Upload raw file bytes via PUT /_storage/...
	putReq := httptest.NewRequest(http.MethodPut, uploadResp.UploadUrl, bytes.NewReader(pdfBytes))
	putReq.AddCookie(sessionCookie)
	putReq.Header.Set("Origin", origin)
	putReq.Header.Set("Content-Type", "application/pdf")
	putRec := httptest.NewRecorder()
	handler.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT %s status=%d body=%s", uploadResp.UploadUrl, putRec.Code, putRec.Body.String())
	}

	// 4b. Confirm after PUT transitions PENDING -> READY
	confirmReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/companies/%d/files/1/confirm", compID), nil)
	confirmReq.AddCookie(sessionCookie)
	confirmReq.Header.Set("Origin", origin)
	confirmRec := httptest.NewRecorder()
	handler.ServeHTTP(confirmRec, confirmReq)
	if confirmRec.Code != http.StatusOK {
		t.Fatalf("POST confirm status=%d body=%s", confirmRec.Code, confirmRec.Body.String())
	}

	// 5. Request download link from API
	dlLinkReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/companies/%d/files/1/download", compID), nil)
	dlLinkReq.AddCookie(sessionCookie)
	dlLinkRec := httptest.NewRecorder()
	handler.ServeHTTP(dlLinkRec, dlLinkReq)
	if dlLinkRec.Code != http.StatusOK {
		t.Fatalf("download link status=%d body=%s", dlLinkRec.Code, dlLinkRec.Body.String())
	}
	var dlPayload struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(dlLinkRec.Body).Decode(&dlPayload); err != nil {
		t.Fatal(err)
	}
	if dlPayload.URL != wantStorageURL {
		t.Fatalf("download URL = %q, want %q", dlPayload.URL, wantStorageURL)
	}

	// 6. Download raw file bytes via GET /_storage/... and confirm Content-Type + body
	getFileReq := httptest.NewRequest(http.MethodGet, dlPayload.URL, nil)
	getFileReq.AddCookie(sessionCookie)
	getFileRec := httptest.NewRecorder()
	handler.ServeHTTP(getFileRec, getFileReq)
	if getFileRec.Code != http.StatusOK {
		t.Fatalf("GET %s status=%d body=%s", dlPayload.URL, getFileRec.Code, getFileRec.Body.String())
	}
	if gotCT := getFileRec.Header().Get("Content-Type"); gotCT != "application/pdf" {
		t.Fatalf("GET %s Content-Type = %q, want application/pdf", dlPayload.URL, gotCT)
	}
	if !bytes.Equal(getFileRec.Body.Bytes(), pdfBytes) {
		t.Fatalf("GET %s body mismatch: got %q, want %q", dlPayload.URL, getFileRec.Body.Bytes(), pdfBytes)
	}

	// 7. Missing storage object returns 404 Not Found
	missingReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/_storage/companies/%d/files/999", compID), nil)
	missingReq.AddCookie(sessionCookie)
	missingRec := httptest.NewRecorder()
	handler.ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("GET missing object status=%d, want %d", missingRec.Code, http.StatusNotFound)
	}
}

func TestResolveStartupDBPath(t *testing.T) {
	homeDir := t.TempDir()
	cfgHome := t.TempDir()
	docsDir := filepath.Join(homeDir, "Documents")
	t.Setenv("HOME", homeDir)
	t.Setenv("SNAP_REAL_HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_DOCUMENTS_DIR", docsDir)

	defaultDB := filepath.Join(docsDir, defaultAppDirName, defaultDBFilename)

	// 1. No flag and no saved config -> uses default Documents path
	resDefault, err := resolveStartupDBPath("")
	if err != nil {
		t.Fatalf("resolveStartupDBPath default failed: %v", err)
	}
	if resDefault.Path != defaultDB || resDefault.DefaultPath != defaultDB || resDefault.MissingSavedPath != "" {
		t.Fatalf("unexpected default resolution: %+v", resDefault)
	}

	// 2. Saved config pointing to missing file -> reports MissingSavedPath instead of creating blank DB
	missingFile := filepath.Join(t.TempDir(), "CloudSync", "kvittoburken.db")
	if err := saveDesktopConfig(desktopConfig{DBPath: missingFile}); err != nil {
		t.Fatal(err)
	}
	resMissing, err := resolveStartupDBPath("")
	if err != nil {
		t.Fatalf("resolveStartupDBPath missing failed: %v", err)
	}
	if resMissing.MissingSavedPath != missingFile || resMissing.Path != "" || !resMissing.FromSavedConfig {
		t.Fatalf("unexpected missing saved resolution: %+v", resMissing)
	}

	// 3. Once saved file exists -> resolves to saved path
	if err := os.MkdirAll(filepath.Dir(missingFile), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(missingFile, []byte{}, 0600); err != nil {
		t.Fatal(err)
	}
	resSaved, err := resolveStartupDBPath("")
	if err != nil {
		t.Fatalf("resolveStartupDBPath existing saved failed: %v", err)
	}
	if resSaved.Path != missingFile || resSaved.MissingSavedPath != "" || !resSaved.FromSavedConfig {
		t.Fatalf("unexpected saved resolution: %+v", resSaved)
	}

	// 4. --file flag overrides saved config even if missing saved config existed
	flagTarget := filepath.Join(t.TempDir(), "override.db")
	resFlag, err := resolveStartupDBPath(flagTarget)
	if err != nil {
		t.Fatalf("resolveStartupDBPath flag failed: %v", err)
	}
	if resFlag.Path != flagTarget || resFlag.FromSavedConfig || resFlag.MissingSavedPath != "" {
		t.Fatalf("unexpected flag resolution: %+v", resFlag)
	}
}

func TestDesktopStorageManager_MoveAndOpenDatabase(t *testing.T) {
	homeDir := t.TempDir()
	cfgHome := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("SNAP_REAL_HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", cfgHome)

	workDir := t.TempDir()
	db1Path := filepath.Join(workDir, "initial", "kvittoburken.db")
	db2Path := filepath.Join(workDir, "backup", "other.db")

	// Seed DB 2 with Company B beforehand, then close it cleanly
	seedMgr, err := newDesktopStorageManager(db2Path)
	if err != nil {
		t.Fatalf("newDesktopStorageManager(seed db2) failed: %v", err)
	}
	if _, err := app.BuildHandler(app.Options{
		Mode:     app.ModeDesktopLocal,
		StaticFS: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
	}); err != nil {
		t.Fatalf("BuildHandler(seed) failed: %v", err)
	}
	if _, err := companies.CreateCompany(t.Context(), "Second DB AB", "556000-0099", companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED); err != nil {
		t.Fatalf("CreateCompany(Second DB AB) failed: %v", err)
	}
	seedMgr.Close()
	_ = sqlite.ClosePath(db2Path)

	// Start active desktop manager on DB 1 with Company A and an uploaded storage object
	mgr, err := newDesktopStorageManager(db1Path)
	if err != nil {
		t.Fatalf("newDesktopStorageManager(db1) failed: %v", err)
	}
	t.Cleanup(mgr.Close)

	handler, err := app.BuildHandler(app.Options{
		Mode:     app.ModeDesktopLocal,
		StaticFS: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
	})
	if err != nil {
		t.Fatalf("BuildHandler(db1) failed: %v", err)
	}

	compAID, err := companies.CreateCompany(t.Context(), "First DB AB", "556000-0011", companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED)
	if err != nil {
		t.Fatalf("CreateCompany(First DB AB) failed: %v", err)
	}
	storageKey := fmt.Sprintf("/_storage/companies/%d/files/1", compAID)
	putRec := httptest.NewRecorder()
	putReq := httptest.NewRequest(http.MethodPut, storageKey, strings.NewReader("receipt-blob-A"))
	putReq.Header.Set("Content-Type", "application/pdf")
	handler.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT %s status=%d", storageKey, putRec.Code)
	}

	list1 := httptest.NewRecorder()
	handler.ServeHTTP(list1, httptest.NewRequest(http.MethodGet, "/api/v1/companies", nil))
	if list1.Code != http.StatusOK || !bytes.Contains(list1.Body.Bytes(), []byte("First DB AB")) {
		t.Fatalf("GET /api/v1/companies before move failed: code=%d", list1.Code)
	}

	// Move & rename DB 1 -> moved/bokforing.db
	movedPath := filepath.Join(workDir, "moved", "bokforing.db")
	gotMoved, err := mgr.MoveDatabase(t.Context(), movedPath)
	if err != nil {
		t.Fatalf("MoveDatabase failed: %v", err)
	}
	if gotMoved != movedPath || mgr.Path() != movedPath {
		t.Fatalf("MoveDatabase path mismatch: got=%q mgr=%q want=%q", gotMoved, mgr.Path(), movedPath)
	}
	if _, statErr := os.Stat(db1Path); !os.IsNotExist(statErr) {
		t.Fatalf("expected old DB path %q to be removed after MoveDatabase, statErr=%v", db1Path, statErr)
	}
	if _, statErr := os.Stat(movedPath); statErr != nil {
		t.Fatalf("expected moved DB path %q to exist: %v", movedPath, statErr)
	}

	cfgAfterMove, err := loadDesktopConfig()
	if err != nil || cfgAfterMove.DBPath != movedPath {
		t.Fatalf("config after move = (%+v, %v), want %q", cfgAfterMove, err, movedPath)
	}

	// Live HTTP handler serves Company A and /_storage object from moved DB
	listAfterMove := httptest.NewRecorder()
	handler.ServeHTTP(listAfterMove, httptest.NewRequest(http.MethodGet, "/api/v1/companies", nil))
	if listAfterMove.Code != http.StatusOK || !bytes.Contains(listAfterMove.Body.Bytes(), []byte("First DB AB")) {
		t.Fatalf("GET /api/v1/companies after move failed: code=%d", listAfterMove.Code)
	}
	getAfterMove := httptest.NewRecorder()
	handler.ServeHTTP(getAfterMove, httptest.NewRequest(http.MethodGet, storageKey, nil))
	if getAfterMove.Code != http.StatusOK || getAfterMove.Body.String() != "receipt-blob-A" {
		t.Fatalf("GET %s after move = (%d, %q)", storageKey, getAfterMove.Code, getAfterMove.Body.String())
	}

	// Switch to existing DB 2 via OpenDatabase -> preserves movedPath and serves Company B
	gotOpened, err := mgr.OpenDatabase(t.Context(), db2Path)
	if err != nil {
		t.Fatalf("OpenDatabase(db2) failed: %v", err)
	}
	if gotOpened != db2Path || mgr.Path() != db2Path {
		t.Fatalf("OpenDatabase path mismatch: got=%q mgr=%q want=%q", gotOpened, mgr.Path(), db2Path)
	}
	if _, statErr := os.Stat(movedPath); statErr != nil {
		t.Fatalf("expected previous DB %q to remain intact after OpenDatabase: %v", movedPath, statErr)
	}

	cfgAfterOpen, err := loadDesktopConfig()
	if err != nil || cfgAfterOpen.DBPath != db2Path {
		t.Fatalf("config after open = (%+v, %v), want %q", cfgAfterOpen, err, db2Path)
	}

	listAfterOpen := httptest.NewRecorder()
	handler.ServeHTTP(listAfterOpen, httptest.NewRequest(http.MethodGet, "/api/v1/companies", nil))
	if listAfterOpen.Code != http.StatusOK ||
		!bytes.Contains(listAfterOpen.Body.Bytes(), []byte("Second DB AB")) ||
		bytes.Contains(listAfterOpen.Body.Bytes(), []byte("First DB AB")) {
		t.Fatalf("GET /api/v1/companies after open did not switch to DB 2: code=%d body=%q", listAfterOpen.Code, listAfterOpen.Body.String())
	}

	// Invalid file rejected without changing active DB or saved config
	badFile := filepath.Join(workDir, "not-sqlite.txt")
	if err := os.WriteFile(badFile, []byte("plain text file content"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.OpenDatabase(t.Context(), badFile); err == nil {
		t.Fatal("expected error opening non-SQLite file")
	}
	if mgr.Path() != db2Path {
		t.Fatalf("active DB path changed after invalid OpenDatabase: %q", mgr.Path())
	}
	cfgAfterBadOpen, err := loadDesktopConfig()
	if err != nil || cfgAfterBadOpen.DBPath != db2Path {
		t.Fatalf("config changed after invalid OpenDatabase: (%+v, %v)", cfgAfterBadOpen, err)
	}
}
