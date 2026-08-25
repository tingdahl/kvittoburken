package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"bokforing/files"
	"bokforing/users"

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
		t.Fatalf("Expected upload_url, got %+v", resp)
	}

	fileIdStr := fmt.Sprintf("%d", resp.FileId)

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
