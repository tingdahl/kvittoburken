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
	"testing"
	"testing/fstest"

	"bokforing/app"
	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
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

func TestDesktopLocalFileUploadAndDownloadFlow(t *testing.T) {
	tmpDir := t.TempDir()
	dbFile := filepath.Join(tmpDir, "Kvittoburken", "kvittoburken.db")

	_, cleanup, err := initDesktopStorage(dbFile)
	if err != nil {
		t.Fatalf("initDesktopStorage failed: %v", err)
	}
	t.Cleanup(cleanup)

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
