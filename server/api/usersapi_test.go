package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"bokforing/storage"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func TestHandleUsersMe(t *testing.T) {
	mockStore := newMockStorageClient()
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})
	storage.BucketName = "test-bucket"

	// Configure the users package-level client to use our mockStore
	users.GetUsersClient().Storage = mockStore
	users.GetUsersClient().BucketName = "test-bucket"
	users.GetUsersClient().ObjectName = "users.v1.pb"
	users.GetUsersClient().Client = users.GetUsersClient()

	// Clear mock database
	mockStore.data["users.v1.pb"] = []byte{}
	mockStore.revisions["users.v1.pb"] = ""

	// Add user to database
	_ = users.GetUsersClient().AddUser("me@example.com", "my-id")

	// Call Handler
	mux := http.NewServeMux()
	HandleUserRoutes(mux, func(next http.Handler) http.Handler { return next })

	// Request with ctx user
	req := httptest.NewRequest("GET", "/api/v1/users/me", nil)
	ctx := users.WithUser(req.Context(), &users.User{ID: "my-id", Email: "me@example.com"})
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var row users.UserProtoRow
	if err := proto.Unmarshal(rr.Body.Bytes(), &row); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if row.Email != "me@example.com" || row.Id != "my-id" {
		t.Errorf("Unexpected user row: %+v", &row)
	}

	// Request when unauthorized (no user context)
	req2 := httptest.NewRequest("GET", "/api/v1/users/me", nil)
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rr2.Code)
	}

	// Request when user not found in DB
	req3 := httptest.NewRequest("GET", "/api/v1/users/me", nil)
	ctx3 := users.WithUser(req3.Context(), &users.User{ID: "other-id", Email: "other@example.com"})
	req3 = req3.WithContext(ctx3)
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", rr3.Code)
	}
}
