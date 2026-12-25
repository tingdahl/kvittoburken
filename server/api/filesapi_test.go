package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
	"bokforing/users"

	"github.com/tingdahl/goutils/storage"
	"google.golang.org/protobuf/proto"
)

func TestFilesAPI_RequestUploadAndDownload(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100008
	compIDStr := fmt.Sprintf("%d", compID)
	userID := "test-user-1"
	u := &users.User{
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}

	mux := http.NewServeMux()
	HandleFilesRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Request file upload using protobuf
	reqPayload := &files.RequestFileUploadRequestProto{
		Name:      "Receipt_Lunch.jpg",
		SizeBytes: 12345,
		Thumbnail: []byte("fake-thumbnail-data"),
		Reference: &files.FileReferenceProto{
			Type: files.ReferenceType_TRANSACTION,
			Id:   1001,
		},
	}
	body, err := proto.Marshal(reqPayload)
	if err != nil {
		t.Fatalf("Failed to marshal request proto: %v", err)
	}

	req := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/files/request-upload", bytes.NewReader(body))
	req.SetPathValue("compid", compIDStr)
	req = req.WithContext(users.WithUser(context.Background(), u))
	w := httptest.NewRecorder()

	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK on request-upload, got %d: %s", w.Code, w.Body.String())
	}

	var resp files.RequestFileUploadResponseProto
	if err := proto.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse upload response proto: %v", err)
	}

	if resp.UploadUrl == "" {
		t.Fatalf("Expected upload_url, got %+v", &resp)
	}

	fileIdStr := fmt.Sprintf("%d", resp.FileId)

	// 1b. Confirm before bytes are uploaded returns 409 Conflict, and file stays hidden from GetFiles
	fc, err := files.CreateFilesClient(context.Background(), compIDStr)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}
	if len(fc.GetFiles()) != 0 {
		t.Fatalf("Expected pending file to be excluded from GetFiles, got %d files", len(fc.GetFiles()))
	}

	reqConfirmMissing := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/files/"+fileIdStr+"/confirm", nil)
	reqConfirmMissing.SetPathValue("compid", compIDStr)
	reqConfirmMissing.SetPathValue("fileid", fileIdStr)
	reqConfirmMissing = reqConfirmMissing.WithContext(users.WithUser(context.Background(), u))
	wConfirmMissing := httptest.NewRecorder()
	mux.ServeHTTP(wConfirmMissing, reqConfirmMissing)
	if wConfirmMissing.Code != http.StatusConflict {
		t.Fatalf("Expected 409 Conflict on confirm without bytes, got %d: %s", wConfirmMissing.Code, wConfirmMissing.Body.String())
	}

	// Write raw bytes to storage and confirm -> 200 OK & file visible via GetFiles
	if _, err := mockStore.WriteRawObject(context.Background(), files.CompanyFileRawObjectName(compIDStr, resp.FileId), []byte("receipt-bytes")); err != nil {
		t.Fatalf("WriteRawObject failed: %v", err)
	}
	reqConfirm := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/files/"+fileIdStr+"/confirm", nil)
	reqConfirm.SetPathValue("compid", compIDStr)
	reqConfirm.SetPathValue("fileid", fileIdStr)
	reqConfirm = reqConfirm.WithContext(users.WithUser(context.Background(), u))
	wConfirm := httptest.NewRecorder()
	mux.ServeHTTP(wConfirm, reqConfirm)
	if wConfirm.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK on confirm after upload, got %d: %s", wConfirm.Code, wConfirm.Body.String())
	}

	fcAfter, err := files.CreateFilesClient(context.Background(), compIDStr)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}
	if len(fcAfter.GetFiles()) != 1 || fcAfter.GetFiles()[0].FileId != resp.FileId {
		t.Fatalf("Expected confirmed file %d in GetFiles, got %+v", resp.FileId, fcAfter.GetFiles())
	}

	// Confirm unknown file ID returns 404 Not Found
	_, _ = mockStore.WriteRawObject(context.Background(), files.CompanyFileRawObjectName(compIDStr, 9999), []byte("orphan"))
	reqConfirmUnknown := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/files/9999/confirm", nil)
	reqConfirmUnknown.SetPathValue("compid", compIDStr)
	reqConfirmUnknown.SetPathValue("fileid", "9999")
	reqConfirmUnknown = reqConfirmUnknown.WithContext(users.WithUser(context.Background(), u))
	wConfirmUnknown := httptest.NewRecorder()
	mux.ServeHTTP(wConfirmUnknown, reqConfirmUnknown)
	if wConfirmUnknown.Code != http.StatusNotFound {
		t.Fatalf("Expected 404 Not Found on confirming unknown file ID, got %d", wConfirmUnknown.Code)
	}

	// 2. Update reference using protobuf
	refPayload := &files.UpdateFileReferenceRequestProto{
		Type: files.ReferenceType_TRANSACTION,
		Id:   2002,
	}
	refBody, err := proto.Marshal(refPayload)
	if err != nil {
		t.Fatalf("Failed to marshal ref proto: %v", err)
	}

	reqRef := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/files/"+fileIdStr+"/reference", bytes.NewReader(refBody))
	reqRef.SetPathValue("compid", compIDStr)
	reqRef.SetPathValue("fileid", fileIdStr)
	reqRef = reqRef.WithContext(users.WithUser(context.Background(), u))
	wRef := httptest.NewRecorder()

	mux.ServeHTTP(wRef, reqRef)
	if wRef.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK on update reference, got %d: %s", wRef.Code, wRef.Body.String())
	}

	// 3. Get download link
	reqDown := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/files/"+fileIdStr+"/download", nil)
	reqDown.SetPathValue("compid", compIDStr)
	reqDown.SetPathValue("fileid", fileIdStr)
	reqDown = reqDown.WithContext(users.WithUser(context.Background(), u))
	wDown := httptest.NewRecorder()

	mux.ServeHTTP(wDown, reqDown)
	if wDown.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK on download link, got %d: %s", wDown.Code, wDown.Body.String())
	}

	var downResp map[string]string
	if err := json.Unmarshal(wDown.Body.Bytes(), &downResp); err != nil || downResp["url"] == "" {
		t.Fatalf("Expected download URL in response, got %s", wDown.Body.String())
	}

	// 4. Delete file
	reqDel := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/files/"+fileIdStr, nil)
	reqDel.SetPathValue("compid", compIDStr)
	reqDel.SetPathValue("fileid", fileIdStr)
	reqDel = reqDel.WithContext(users.WithUser(context.Background(), u))
	wDel := httptest.NewRecorder()

	mux.ServeHTTP(wDel, reqDel)
	if wDel.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK on delete file, got %d: %s", wDel.Code, wDel.Body.String())
	}

	// Verify delete on non-existent file returns 404
	reqDel2 := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/files/"+fileIdStr, nil)
	reqDel2.SetPathValue("compid", compIDStr)
	reqDel2.SetPathValue("fileid", fileIdStr)
	reqDel2 = reqDel2.WithContext(users.WithUser(context.Background(), u))
	wDel2 := httptest.NewRecorder()

	mux.ServeHTTP(wDel2, reqDel2)
	if wDel2.Code != http.StatusNotFound {
		t.Fatalf("Expected 404 Not Found on deleting already deleted file, got %d", wDel2.Code)
	}
	_ = userID
}

func TestFilesAPI_Permissions(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100009
	compIDStr := fmt.Sprintf("%d", compID)
	readOnlyUser := &users.User{
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}

	mux := http.NewServeMux()
	HandleFilesRoutes(mux, func(next http.Handler) http.Handler { return next })

	// ReadOnly user attempting upload should be Forbidden (403)
	reqPayload := &files.RequestFileUploadRequestProto{
		Name: "test.pdf",
	}
	body, _ := proto.Marshal(reqPayload)

	req := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/files/request-upload", bytes.NewReader(body))
	req.SetPathValue("compid", compIDStr)
	req = req.WithContext(users.WithUser(context.Background(), readOnlyUser))
	w := httptest.NewRecorder()

	mux.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("Expected 403 Forbidden for read-only user on upload, got %d", w.Code)
	}

	// Unauthenticated user should be Unauthorized (401)
	reqUnauth := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/files", nil)
	reqUnauth.SetPathValue("compid", compIDStr)
	wUnauth := httptest.NewRecorder()

	mux.ServeHTTP(wUnauth, reqUnauth)
	if wUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized for nil user, got %d", wUnauth.Code)
	}
}

func TestFilesAPI_Validation(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100010
	compIDStr := fmt.Sprintf("%d", compID)
	adminUser := &users.User{
		ID: "test-admin",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}

	mux := http.NewServeMux()
	HandleFilesRoutes(mux, func(next http.Handler) http.Handler { return next })

	testCases := []struct {
		name           string
		fileName       string
		sizeBytes      int64
		expectedCode   int
		expectedErrKey string
	}{
		{"Invalid empty name", "", 1024, http.StatusUnprocessableEntity, "ERROR_INVALID_FILE_NAME"},
		{"Path traversal relative name", "../../etc/passwd", 1024, http.StatusUnprocessableEntity, "ERROR_INVALID_FILE_TYPE"},
		{"Unsupported extension", "malware.exe", 1024, http.StatusUnprocessableEntity, "ERROR_INVALID_FILE_TYPE"},
		{"HTML attachment blocked", "xss.html", 1024, http.StatusUnprocessableEntity, "ERROR_INVALID_FILE_TYPE"},
		{"Zero size", "valid.pdf", 0, http.StatusUnprocessableEntity, "ERROR_INVALID_FILE_SIZE"},
		{"Negative size", "valid.pdf", -10, http.StatusUnprocessableEntity, "ERROR_INVALID_FILE_SIZE"},
		{"Image at exact 3MB limit", "receipt.jpg", files.MaxImageUploadSizeBytes, http.StatusOK, ""},
		{"Image over 3MB limit", "receipt.jpg", files.MaxImageUploadSizeBytes + 1, http.StatusUnprocessableEntity, "ERROR_IMAGE_TOO_LARGE"},
		{"PNG over 3MB limit", "scan.png", files.MaxImageUploadSizeBytes + 1, http.StatusUnprocessableEntity, "ERROR_IMAGE_TOO_LARGE"},
		{"PDF at exact 15MB limit", "invoice.pdf", files.MaxPDFUploadSizeBytes, http.StatusOK, ""},
		{"PDF over 15MB limit", "invoice.pdf", files.MaxPDFUploadSizeBytes + 1, http.StatusUnprocessableEntity, "ERROR_PDF_TOO_LARGE"},
		{"Valid PDF", "invoice_2026.pdf", 2048, http.StatusOK, ""},
		{"Valid JPEG with path to be cleaned", "folder/subfolder/receipt.jpg", 4096, http.StatusOK, ""},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reqPayload := &files.RequestFileUploadRequestProto{
				Name:      tc.fileName,
				SizeBytes: tc.sizeBytes,
			}
			body, _ := proto.Marshal(reqPayload)

			req := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/files/request-upload", bytes.NewReader(body))
			req.SetPathValue("compid", compIDStr)
			req = req.WithContext(users.WithUser(context.Background(), adminUser))
			w := httptest.NewRecorder()

			mux.ServeHTTP(w, req)
			if w.Code != tc.expectedCode {
				t.Fatalf("Case %q: expected status %d, got %d: %s", tc.name, tc.expectedCode, w.Code, w.Body.String())
			}
			if tc.expectedErrKey != "" {
				var apiErr common.ApiError
				if err := proto.Unmarshal(w.Body.Bytes(), &apiErr); err != nil {
					t.Fatalf("Case %q: failed to decode ApiError: %v", tc.name, err)
				}
				if apiErr.ErrorKey != tc.expectedErrKey {
					t.Fatalf("Case %q: ErrorKey = %q, want %q", tc.name, apiErr.ErrorKey, tc.expectedErrKey)
				}
			}
		})
	}
}

func TestFilesAPI_ConfirmRejectsOversizedUpload(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100011
	compIDStr := fmt.Sprintf("%d", compID)
	adminUser := &users.User{
		ID: "test-admin",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}

	mux := http.NewServeMux()
	HandleFilesRoutes(mux, func(next http.Handler) http.Handler { return next })

	// Request upload announcing 100 bytes
	reqPayload := &files.RequestFileUploadRequestProto{
		Name:      "receipt.jpg",
		SizeBytes: 100,
	}
	body, _ := proto.Marshal(reqPayload)
	req := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/files/request-upload", bytes.NewReader(body))
	req.SetPathValue("compid", compIDStr)
	req = req.WithContext(users.WithUser(context.Background(), adminUser))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on request-upload, got %d: %s", w.Code, w.Body.String())
	}

	var resp files.RequestFileUploadResponseProto
	if err := proto.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	fileIdStr := fmt.Sprintf("%d", resp.FileId)
	rawObj := files.CompanyFileRawObjectName(compIDStr, resp.FileId)

	// Upload 200 bytes (larger than announced 100)
	if _, err := mockStore.WriteRawObject(context.Background(), rawObj, make([]byte, 200)); err != nil {
		t.Fatalf("WriteRawObject failed: %v", err)
	}

	reqConfirm := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/files/"+fileIdStr+"/confirm", nil)
	reqConfirm.SetPathValue("compid", compIDStr)
	reqConfirm.SetPathValue("fileid", fileIdStr)
	reqConfirm = reqConfirm.WithContext(users.WithUser(context.Background(), adminUser))
	wConfirm := httptest.NewRecorder()
	mux.ServeHTTP(wConfirm, reqConfirm)

	if wConfirm.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Request Entity Too Large, got %d: %s", wConfirm.Code, wConfirm.Body.String())
	}
	var apiErr common.ApiError
	if err := proto.Unmarshal(wConfirm.Body.Bytes(), &apiErr); err != nil {
		t.Fatalf("failed to unmarshal confirm ApiError: %v", err)
	}
	if apiErr.ErrorKey != "ERROR_UPLOAD_SIZE_EXCEEDED" {
		t.Fatalf("ErrorKey = %q, want ERROR_UPLOAD_SIZE_EXCEEDED", apiErr.ErrorKey)
	}

	// Verify raw object and pending catalog entry were removed
	if _, _, err := mockStore.ReadRawObject(context.Background(), rawObj); err == nil {
		t.Fatalf("expected oversized raw object deleted")
	}
	fc, _ := files.CreateFilesClient(context.Background(), compIDStr)
	if fc.GetFile(resp.FileId) != nil {
		t.Fatalf("expected pending catalog entry removed")
	}
}

type countingIncomingStorageClient struct {
	*mockStorageClient
	mu                sync.Mutex
	incomingListCalls int
}

func (c *countingIncomingStorageClient) ListObjects(ctx context.Context, prefix string) ([]storage.StorageObject, error) {
	if strings.HasPrefix(prefix, common.IncomingAttachmentsPathPrefix+"/") {
		c.mu.Lock()
		c.incomingListCalls++
		c.mu.Unlock()
	}
	return c.mockStorageClient.ListObjects(ctx, prefix)
}

func (c *countingIncomingStorageClient) getIncomingListCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.incomingListCalls
}

type denyWriteAccessChecker struct {
	AllowAllAccessChecker
}

func (denyWriteAccessChecker) CanWriteCompany(context.Context, *users.User, int64) (bool, error) {
	return false, nil
}

func seedActiveCompany(t *testing.T, store storage.StorageClient, compID int64) {
	t.Helper()
	compData, err := proto.Marshal(&companies.CompanyProtoRow{
		Id:     compID,
		Name:   "Test AB",
		Status: companies.CompanyProtoRow_COMPANY_STATUS_ACTIVE,
	})
	if err != nil {
		t.Fatalf("marshal company failed: %v", err)
	}
	compObj := fmt.Sprintf("%s/company.v1.pb.zst", common.CompanyPathPrefix(fmt.Sprintf("%d", compID)))
	if _, err := store.WriteObject(context.Background(), compObj, compData); err != nil {
		t.Fatalf("write company failed: %v", err)
	}
}

func TestFilesAPI_IncomingEmailIngestionGating(t *testing.T) {
	baseStore := newMockStorageClient()
	countingStore := &countingIncomingStorageClient{mockStorageClient: baseStore}
	setupAPIEnv(baseStore)
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return countingStore, nil
	})
	companies.SetStorageClientForTest(countingStore)

	var compID int64 = 100020
	compIDStr := fmt.Sprintf("%d", compID)
	seedActiveCompany(t, baseStore, compID)

	adminUser := &users.User{
		ID: "admin-1",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readUser := &users.User{
		ID: "reader-1",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}

	mux := http.NewServeMux()
	HandleFilesRoutes(mux, func(next http.Handler) http.Handler { return next })

	incomingKey := common.IncomingAttachmentsPrefix(compIDStr) + "1766412345000_550e8400-e29b-41d4-a716-446655440000_emailed.pdf"
	pdfBytes := []byte("%PDF-1.4\nemailed receipt\n%%EOF\n")
	_, _ = baseStore.WriteRawObject(context.Background(), incomingKey, pdfBytes)

	prevChecker := GetAccessChecker()
	t.Cleanup(func() { SetAccessChecker(prevChecker) })

	doGetCatalog := func(u *users.User) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/files", nil)
		req.SetPathValue("compid", compIDStr)
		req = req.WithContext(users.WithUser(context.Background(), u))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}

	// 1. INCOMING_EMAIL_DOMAIN unset -> skips incoming check completely
	t.Setenv(common.EnvIncomingEmailDomain, "")
	if w := doGetCatalog(adminUser); w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK when domain unset, got %d", w.Code)
	}
	if calls := countingStore.getIncomingListCalls(); calls != 0 {
		t.Fatalf("expected 0 incoming ListObjects calls when domain unset, got %d", calls)
	}

	// 2. Domain set, inactive subscription (AccessChecker returns false) -> skips incoming check completely
	t.Setenv(common.EnvIncomingEmailDomain, "email.kvittoburken.se")
	SetAccessChecker(denyWriteAccessChecker{})
	if w := doGetCatalog(adminUser); w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK when subscription inactive, got %d", w.Code)
	}
	if calls := countingStore.getIncomingListCalls(); calls != 0 {
		t.Fatalf("expected 0 incoming ListObjects calls when subscription inactive, got %d", calls)
	}

	// 3. Domain set, active subscription, read-only user -> skips incoming check completely
	SetAccessChecker(AllowAllAccessChecker{})
	if w := doGetCatalog(readUser); w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for read-only user, got %d", w.Code)
	}
	if calls := countingStore.getIncomingListCalls(); calls != 0 {
		t.Fatalf("expected 0 incoming ListObjects calls for read-only user, got %d", calls)
	}

	// 4. Domain set, active subscription, writable user -> ingests incoming attachment and deletes source object
	if w := doGetCatalog(adminUser); w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for admin user, got %d", w.Code)
	}
	if calls := countingStore.getIncomingListCalls(); calls != 1 {
		t.Fatalf("expected 1 incoming ListObjects call, got %d", calls)
	}

	fc, err := files.CreateFilesClient(context.Background(), compIDStr)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}
	ready := fc.GetFiles()
	if len(ready) != 1 || ready[0].Name != "emailed.pdf" {
		t.Fatalf("expected emailed.pdf ingested into catalog, got %+v", ready)
	}
	if _, _, err := baseStore.ReadRawObject(context.Background(), incomingKey); err == nil {
		t.Fatalf("expected incoming object deleted after ingest")
	}
}

func TestFilesAPI_UpdateThumbnail(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100021
	compIDStr := fmt.Sprintf("%d", compID)
	adminUser := &users.User{
		ID: "admin-1",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readUser := &users.User{
		ID: "reader-1",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}

	fc, _ := files.CreateFilesClient(context.Background(), compIDStr)
	meta, _ := fc.AddFile(context.Background(), &files.FileMetadataProto{
		Name:      "receipt.pdf",
		SizeBytes: 512,
		Status:    files.FileStatus_FILE_STATUS_READY,
	}, []byte("admin-1"))
	fileIDStr := fmt.Sprintf("%d", meta.FileId)

	mux := http.NewServeMux()
	HandleFilesRoutes(mux, func(next http.Handler) http.Handler { return next })

	validPNG := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, []byte("thumb")...)
	body, _ := proto.Marshal(&files.UpdateFileThumbnailRequestProto{Thumbnail: validPNG})

	// Read-only user rejected with 403
	reqRO := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/files/"+fileIDStr+"/thumbnail", bytes.NewReader(body))
	reqRO.SetPathValue("compid", compIDStr)
	reqRO.SetPathValue("fileid", fileIDStr)
	reqRO = reqRO.WithContext(users.WithUser(context.Background(), readUser))
	wRO := httptest.NewRecorder()
	mux.ServeHTTP(wRO, reqRO)
	if wRO.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for read-only user, got %d", wRO.Code)
	}

	// Invalid thumbnail rejected with 422
	badBody, _ := proto.Marshal(&files.UpdateFileThumbnailRequestProto{Thumbnail: []byte("bad")})
	reqBad := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/files/"+fileIDStr+"/thumbnail", bytes.NewReader(badBody))
	reqBad.SetPathValue("compid", compIDStr)
	reqBad.SetPathValue("fileid", fileIDStr)
	reqBad = reqBad.WithContext(users.WithUser(context.Background(), adminUser))
	wBad := httptest.NewRecorder()
	mux.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid thumbnail, got %d", wBad.Code)
	}

	// Unknown file ID returns 404
	reqMissing := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/files/9999/thumbnail", bytes.NewReader(body))
	reqMissing.SetPathValue("compid", compIDStr)
	reqMissing.SetPathValue("fileid", "9999")
	reqMissing = reqMissing.WithContext(users.WithUser(context.Background(), adminUser))
	wMissing := httptest.NewRecorder()
	mux.ServeHTTP(wMissing, reqMissing)
	if wMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown file ID, got %d", wMissing.Code)
	}

	// Valid thumbnail returns 200 and updates catalog
	reqOK := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/files/"+fileIDStr+"/thumbnail", bytes.NewReader(body))
	reqOK.SetPathValue("compid", compIDStr)
	reqOK.SetPathValue("fileid", fileIDStr)
	reqOK = reqOK.WithContext(users.WithUser(context.Background(), adminUser))
	wOK := httptest.NewRecorder()
	mux.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid thumbnail, got %d: %s", wOK.Code, wOK.Body.String())
	}

	fcAfter, _ := files.CreateFilesClient(context.Background(), compIDStr)
	if string(fcAfter.GetFile(meta.FileId).Thumbnail) != string(validPNG) {
		t.Fatalf("expected thumbnail persisted in catalog")
	}
}
