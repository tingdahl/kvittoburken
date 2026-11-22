package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"bokforing/invitations"
	"bokforing/notifications"
	"bokforing/users"

	goutilsauth "github.com/tingdahl/goutils/auth"
)

func TestCompanyUsersAndInvitationsFlow(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)
	invitations.ResetForTesting()
	if err := invitations.Init(mockStore, "companies"); err != nil {
		t.Fatalf("invitations.Init failed: %v", err)
	}
	notifications.RegisterGeneratedTemplates()

	tm := goutilsauth.NewInvitationTokenManager("test-invite-secret-1234567890")
	svc := invitations.NewService(tm, users.GetUsersClient())
	SetInvitationService(svc)
	defer SetInvitationService(nil)

	var compID int64 = 100001
	compIDStr := fmt.Sprintf("%d", compID)

	admin := &users.User{
		ID:    "admin-1",
		Email: "admin@example.com",
		Name:  "Admin User",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	_ = users.GetUsersClient().AddUser(admin.Email, admin.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), admin.ID, compID, users.RoleAdmin)

	invitee := &users.User{
		ID:    "user-2",
		Email: "invitee@example.com",
		Name:  "Invited User",
	}
	_ = users.GetUsersClient().AddUser(invitee.Email, invitee.ID)

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	// 1. List users -> should include admin
	reqList := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/users", nil)
	reqList = reqList.WithContext(users.WithUser(reqList.Context(), admin))
	rrList := httptest.NewRecorder()
	mux.ServeHTTP(rrList, reqList)
	if rrList.Code != http.StatusOK {
		t.Fatalf("list users status = %d, body = %s", rrList.Code, rrList.Body.String())
	}
	var listed []companyUserItem
	if err := json.Unmarshal(rrList.Body.Bytes(), &listed); err != nil {
		t.Fatalf("unmarshal users failed: %v", err)
	}
	if len(listed) != 1 || listed[0].Email != admin.Email {
		t.Fatalf("expected [admin], got %+v", listed)
	}

	// 2. Create invitation for invitee as Contributor
	body, _ := json.Marshal(map[string]any{"email": invitee.Email, "role": int32(users.RoleContributor)})
	reqInv := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/invitations", bytes.NewReader(body))
	reqInv = reqInv.WithContext(users.WithUser(reqInv.Context(), admin))
	rrInv := httptest.NewRecorder()
	mux.ServeHTTP(rrInv, reqInv)
	if rrInv.Code != http.StatusCreated {
		t.Fatalf("create invite status = %d, body = %s", rrInv.Code, rrInv.Body.String())
	}
	var invView invitations.View
	if err := json.Unmarshal(rrInv.Body.Bytes(), &invView); err != nil {
		t.Fatalf("unmarshal invite view failed: %v", err)
	}
	if invView.InviteToken == "" || invView.InviteURL == "" {
		t.Fatalf("expected non-empty invite token and url, got %+v", invView)
	}

	// 3. Accept invitation as invitee
	acceptBody, _ := json.Marshal(map[string]string{"token": invView.InviteToken})
	reqAcc := httptest.NewRequest("POST", "/api/v1/invitations/accept", bytes.NewReader(acceptBody))
	reqAcc = reqAcc.WithContext(users.WithUser(reqAcc.Context(), invitee))
	rrAcc := httptest.NewRecorder()
	mux.ServeHTTP(rrAcc, reqAcc)
	if rrAcc.Code != http.StatusOK {
		t.Fatalf("accept invite status = %d, body = %s", rrAcc.Code, rrAcc.Body.String())
	}

	// 4. List users again -> both admin and invitee should appear
	reqList2 := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/users", nil)
	reqList2 = reqList2.WithContext(users.WithUser(reqList2.Context(), admin))
	rrList2 := httptest.NewRecorder()
	mux.ServeHTTP(rrList2, reqList2)
	var listed2 []companyUserItem
	_ = json.Unmarshal(rrList2.Body.Bytes(), &listed2)
	if len(listed2) != 2 {
		t.Fatalf("expected 2 users after accept, got %+v", listed2)
	}

	// 5. Cannot remove the only admin
	reqDelAdmin := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/users/"+admin.ID, nil)
	reqDelAdmin = reqDelAdmin.WithContext(users.WithUser(reqDelAdmin.Context(), admin))
	rrDelAdmin := httptest.NewRecorder()
	mux.ServeHTTP(rrDelAdmin, reqDelAdmin)
	if rrDelAdmin.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 removing last admin, got %d", rrDelAdmin.Code)
	}

	// 6. Can remove non-admin invitee
	reqDelInv := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/users/"+invitee.ID, nil)
	reqDelInv = reqDelInv.WithContext(users.WithUser(reqDelInv.Context(), admin))
	rrDelInv := httptest.NewRecorder()
	mux.ServeHTTP(rrDelInv, reqDelInv)
	if rrDelInv.Code != http.StatusOK {
		t.Fatalf("expected 200 removing invitee, got %d: %s", rrDelInv.Code, rrDelInv.Body.String())
	}
}
