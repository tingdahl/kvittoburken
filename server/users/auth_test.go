package users

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFormatOSUserDisplayName(t *testing.T) {
	cases := []struct {
		name        string
		displayName string
		username    string
		want        string
	}{
		{
			name:        "full display name",
			displayName: "Kristofer Tingdahl",
			username:    "kristofer",
			want:        "Kristofer Tingdahl",
		},
		{
			name:        "linux gecos commas",
			displayName: "Kristofer Tingdahl,,,",
			username:    "kristofer",
			want:        "Kristofer Tingdahl",
		},
		{
			name:        "windows domain username",
			displayName: "",
			username:    `DESKTOP-123\kristofer`,
			want:        "kristofer",
		},
		{
			name:        "plain unix username",
			displayName: "",
			username:    "kristofer",
			want:        "kristofer",
		},
		{
			name:        "both empty",
			displayName: "",
			username:    "",
			want:        "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatOSUserDisplayName(tc.displayName, tc.username); got != tc.want {
				t.Fatalf("formatOSUserDisplayName(%q, %q) = %q, want %q", tc.displayName, tc.username, got, tc.want)
			}
		})
	}
}

func TestLocalSingleUserMiddleware(t *testing.T) {
	var gotUser *User
	handler := LocalSingleUserMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = GetUser(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	if gotUser == nil {
		t.Fatal("expected user in context, got nil")
	}
	if gotUser.ID != "local-user" {
		t.Errorf("gotUser.ID = %q, want %q", gotUser.ID, "local-user")
	}
	if gotUser.Name == "" {
		t.Error("expected non-empty gotUser.Name")
	}
	if !gotUser.LocalSingleUser {
		t.Error("expected gotUser.LocalSingleUser to be true")
	}
}
