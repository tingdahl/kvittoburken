//go:build !exclude_sqlite && !exclude_static && !no_static

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"bokforing/companies"
	"bokforing/users"

	"github.com/gorilla/mux"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/sqlite"
	"google.golang.org/protobuf/proto"
)

func TestBuildHandler_DesktopLocalMode_SQLiteAndStaticFS(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "kvittoburken.db")
	t.Setenv("STORAGE_PROVIDER", sqlite.DriverName)
	t.Setenv(sqlite.EnvSQLiteStoragePath, dbPath)

	prevMounters := storageRouteMounters
	storageRouteMounters = append(storageRouteMounters, func(mainMux *http.ServeMux, sc storage.StorageClient, authMW func(http.Handler) http.Handler) bool {
		sqc, ok := sc.(*sqlite.SQLiteStorageClient)
		if !ok {
			return false
		}
		r := mux.NewRouter()
		if err := sqlite.RegisterRoutes(r, sqc, sqlite.DefaultRoutePrefix); err != nil {
			t.Fatalf("sqlite.RegisterRoutes failed: %v", err)
		}
		mainMux.Handle(sqlite.DefaultRoutePrefix+"/", authMW(r))
		return true
	})

	t.Cleanup(func() {
		storageRouteMounters = prevMounters
		if sc, err := storage.NewStorageClient(); err == nil {
			if sqc, ok := sc.(*sqlite.SQLiteStorageClient); ok {
				_ = sqc.Close()
			}
		}
	})

	staticFS := fstest.MapFS{
		"app.html": {Data: []byte("<html><body>Local App</body></html>")},
	}

	handler, err := BuildHandler(Options{
		Mode:     ModeDesktopLocal,
		StaticFS: staticFS,
	})
	if err != nil {
		t.Fatalf("BuildHandler(ModeDesktopLocal) failed: %v", err)
	}

	// 1. Capabilities endpoint reports local single-user mode
	capReq := httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
	capRec := httptest.NewRecorder()
	handler.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/capabilities status=%d, body=%s", capRec.Code, capRec.Body.String())
	}
	var caps capabilitiesResponse
	if err := json.NewDecoder(capRec.Body).Decode(&caps); err != nil {
		t.Fatalf("decode capabilities failed: %v", err)
	}
	if caps.Mode != "local" || caps.MultiUser || caps.AuthRequired {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	// 2. Root redirects to /app and embedded StaticFS serves app.html
	rootReq := httptest.NewRequest(http.MethodGet, "/", nil)
	rootRec := httptest.NewRecorder()
	handler.ServeHTTP(rootRec, rootReq)
	if rootRec.Code != http.StatusFound || rootRec.Header().Get("Location") != "/app" {
		t.Fatalf("GET / failed: status=%d location=%q", rootRec.Code, rootRec.Header().Get("Location"))
	}

	spaReq := httptest.NewRequest(http.MethodGet, "/app", nil)
	spaRec := httptest.NewRecorder()
	handler.ServeHTTP(spaRec, spaReq)
	if spaRec.Code != http.StatusOK || !strings.Contains(spaRec.Body.String(), "Local App") {
		t.Fatalf("GET /app failed: status=%d body=%q", spaRec.Code, spaRec.Body.String())
	}

	// 3. /api/v1/users/me works without Authorization header
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	meRec := httptest.NewRecorder()
	handler.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/users/me status=%d, body=%s", meRec.Code, meRec.Body.String())
	}
	var me users.UserProtoRow
	if err := proto.Unmarshal(meRec.Body.Bytes(), &me); err != nil {
		t.Fatalf("unmarshal UserProtoRow failed: %v", err)
	}
	if me.Id != "local-user" {
		t.Errorf("expected local-user, got %q", me.Id)
	}

	// 4. Create company + list companies + fetch accounting over /_storage without JWT
	createBody, _ := proto.Marshal(&companies.CompanyProtoRow{
		Name:        "Lokal Firma AB",
		CompanyType: companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED,
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/companies", bytes.NewReader(createBody))
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/companies status=%d, body=%s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(createRec.Body).Decode(&created); err != nil || created.ID == "" {
		t.Fatalf("decode created company failed: err=%v, id=%q", err, created.ID)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/companies", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/companies status=%d", listRec.Code)
	}
	var listResp companies.CompaniesProto
	if err := proto.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal CompaniesProto failed: %v", err)
	}
	if len(listResp.Companies) != 1 || listResp.Companies[0].Name != "Lokal Firma AB" {
		t.Fatalf("unexpected listed companies: %+v", listResp.Companies)
	}

	// GET /api/v1/companies/{id}/accounting -> 200 JSON {"url": "/_storage/..."} -> 200 zstd object
	accReq := httptest.NewRequest(http.MethodGet, "/api/v1/companies/"+created.ID+"/accounting", nil)
	accRec := httptest.NewRecorder()
	handler.ServeHTTP(accRec, accReq)
	if accRec.Code != http.StatusOK {
		t.Fatalf("GET accounting status=%d, want 200. body=%s", accRec.Code, accRec.Body.String())
	}
	var signedResp struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(accRec.Body).Decode(&signedResp); err != nil {
		t.Fatalf("decode signed url response failed: %v", err)
	}
	if !strings.HasPrefix(signedResp.URL, "/_storage/") {
		t.Fatalf("expected /_storage/ URL, got %q", signedResp.URL)
	}
	objReq := httptest.NewRequest(http.MethodGet, signedResp.URL, nil)
	objRec := httptest.NewRecorder()
	handler.ServeHTTP(objRec, objReq)
	if objRec.Code != http.StatusOK {
		t.Fatalf("GET %s status=%d", signedResp.URL, objRec.Code)
	}

	// 5. Server-only admin/auth/client-log endpoints are disabled in local mode
	for _, disabled := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/siteadmin/companies"},
		{http.MethodGet, "/api/v1/auth/google/login"},
		{http.MethodPost, "/api/v1/client-logs"},
	} {
		req := httptest.NewRequest(disabled.method, disabled.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code >= 200 && rec.Code < 300 {
			t.Errorf("expected %s %s to not succeed in local mode, got %d", disabled.method, disabled.path, rec.Code)
		}
	}
}
