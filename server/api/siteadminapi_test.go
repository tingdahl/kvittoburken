package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bokforing/common"
	"bokforing/siteadmin"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func TestCompanyBillingEndpoints(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctx := context.Background()
	compID := int64(500)
	compIDStr := fmt.Sprintf("%d", compID)

	// Add test receipt with PDF
	adminClient := siteadmin.GetSiteAdminClient()
	_, _ = adminClient.SetPaidUntil(ctx, compID, 20270101, "admin")

	pdfContent := []byte("%PDF-1.4 test invoice content")
	receipt := &siteadmin.PaymentReceiptProto{
		Id:                  "rec-test-1",
		InvoiceId:           "INV-500-1",
		DateId:              20260831,
		AmountCents:         24900,
		Currency:            "SEK",
		ExtendedUntilDateid: 20270630,
	}
	_, err := adminClient.AddReceipt(ctx, compID, &siteadmin.AddReceiptRequestProto{
		Receipt:     receipt,
		PdfContent:  pdfContent,
		PdfFilename: "faktura-500-1.pdf",
	}, "admin")
	if err != nil {
		t.Fatalf("AddReceipt failed: %v", err)
	}

	mux := http.NewServeMux()
	HandleSiteAdminRoutes(mux, func(next http.Handler) http.Handler { return next })

	// User 1: Authorized member on company 500
	user1 := &users.User{
		ID:    "user-member",
		Email: "member@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}

	// User 2: Non-member user
	user2 := &users.User{
		ID:    "user-stranger",
		Email: "stranger@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: 999, Role: users.RoleReader},
		},
	}

	// User 3: Site Admin (role on SiteAdminCompanyID = 1)
	user3 := &users.User{
		ID:    "user-siteadmin",
		Email: "root@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: common.SiteAdminCompanyID, Role: users.RoleAdmin},
		},
	}

	// 1. GET /api/v1/companies/{compid}/billing - Authorized (Protobuf)
	req := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/billing", nil)
	req = req.WithContext(users.WithUser(req.Context(), user1))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for member, got %d: %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get(common.ContentTypeString); ct != common.ContentTypeApplicationProtobuf {
		t.Errorf("Expected Content-Type protobuf, got %s", ct)
	}

	var resp siteadmin.CompanyAdminSettingsProto
	if err := proto.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to decode protobuf billing response: %v", err)
	}
	if resp.CompanyId != compID || resp.PaidUntilDateid != 20270630 || len(resp.Receipts) != 1 {
		t.Errorf("Unexpected billing response: %+v", &resp)
	}
	if resp.Receipts[0].InvoiceId != "INV-500-1" || resp.Receipts[0].ReceiptFileId <= 0 {
		t.Errorf("Unexpected receipt item: %+v", resp.Receipts[0])
	}

	// 2. GET /api/v1/companies/{compid}/billing - Forbidden
	reqForbidden := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/billing", nil)
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), user2))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for stranger, got %d", rrForbidden.Code)
	}

	// 3. GET /api/v1/companies/{compid}/billing/receipts/{receiptid}/download
	reqDownload := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/billing/receipts/rec-test-1/download", nil)
	reqDownload = reqDownload.WithContext(users.WithUser(reqDownload.Context(), user1))
	rrDownload := httptest.NewRecorder()
	mux.ServeHTTP(rrDownload, reqDownload)

	if rrDownload.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for PDF download link, got %d", rrDownload.Code)
	}
	if ct := rrDownload.Header().Get(common.ContentTypeString); !strings.HasPrefix(ct, common.ContentTypeApplicationJson) {
		t.Errorf("Expected Content-Type starting with application/json, got %s", ct)
	}

	var downloadResp map[string]string
	if err := json.Unmarshal(rrDownload.Body.Bytes(), &downloadResp); err != nil {
		t.Fatalf("Failed to decode signed url response: %v", err)
	}
	if downloadResp["url"] == "" {
		t.Errorf("Expected non-empty url in download response: %+v", downloadResp)
	}

	// 4. Site Admin: GET /api/v1/siteadmin/companies (Protobuf)
	reqSiteList := httptest.NewRequest("GET", "/api/v1/siteadmin/companies", nil)
	reqSiteList = reqSiteList.WithContext(users.WithUser(reqSiteList.Context(), user3))
	rrSiteList := httptest.NewRecorder()
	mux.ServeHTTP(rrSiteList, reqSiteList)

	if rrSiteList.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for siteadmin list, got %d: %s", rrSiteList.Code, rrSiteList.Body.String())
	}
	var siteDoc siteadmin.SiteAdminProto
	if err := proto.Unmarshal(rrSiteList.Body.Bytes(), &siteDoc); err != nil {
		t.Fatalf("Failed to decode siteadmin doc: %v", err)
	}
	if len(siteDoc.Companies) != 1 {
		t.Errorf("Expected 1 company in siteadmin list, got %d", len(siteDoc.Companies))
	}

	// 5. Site Admin: PUT /api/v1/siteadmin/companies/{compid}/license (Protobuf)
	updateReqProto := &siteadmin.CompanyAdminSettingsProto{
		PaidUntilDateid: 20281231,
	}
	updatePayload, _ := proto.Marshal(updateReqProto)
	reqUpdate := httptest.NewRequest("PUT", "/api/v1/siteadmin/companies/"+compIDStr+"/license", bytes.NewReader(updatePayload))
	reqUpdate = reqUpdate.WithContext(users.WithUser(reqUpdate.Context(), user3))
	rrUpdate := httptest.NewRecorder()
	mux.ServeHTTP(rrUpdate, reqUpdate)

	if rrUpdate.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for siteadmin update, got %d: %s", rrUpdate.Code, rrUpdate.Body.String())
	}

	updatedSettings := adminClient.GetCompanyAdminSettings(compID)
	if updatedSettings.PaidUntilDateid != 20281231 {
		t.Errorf("Expected PaidUntilDateid 20281231, got %d", updatedSettings.PaidUntilDateid)
	}

	// 6. Site Admin: POST /api/v1/siteadmin/companies/{compid}/receipts (Protobuf)
	addReceiptReq := &siteadmin.AddReceiptRequestProto{
		Receipt: &siteadmin.PaymentReceiptProto{
			Id:                  "rec-proto-2",
			InvoiceId:           "INV-500-2",
			DateId:              20260901,
			AmountCents:         9900,
			Currency:            "SEK",
			ExtendedUntilDateid: 20290101,
		},
		PdfContent:  []byte("%PDF-1.4 second receipt"),
		PdfFilename: "inv-2.pdf",
	}
	addReceiptPayload, _ := proto.Marshal(addReceiptReq)

	reqAddReceipt := httptest.NewRequest("POST", "/api/v1/siteadmin/companies/"+compIDStr+"/receipts", bytes.NewReader(addReceiptPayload))
	reqAddReceipt = reqAddReceipt.WithContext(users.WithUser(reqAddReceipt.Context(), user3))
	rrAddReceipt := httptest.NewRecorder()
	mux.ServeHTTP(rrAddReceipt, reqAddReceipt)

	if rrAddReceipt.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created for receipt upload, got %d: %s", rrAddReceipt.Code, rrAddReceipt.Body.String())
	}

	finalSettings := adminClient.GetCompanyAdminSettings(compID)
	if len(finalSettings.Receipts) != 2 || finalSettings.PaidUntilDateid != 20290101 {
		t.Errorf("Expected 2 receipts and 20290101 paid_until, got %+v", finalSettings)
	}

	// 7. Site Admin: GET /api/v1/siteadmin/settings (Protobuf)
	reqGetSettings := httptest.NewRequest("GET", "/api/v1/siteadmin/settings", nil)
	reqGetSettings = reqGetSettings.WithContext(users.WithUser(reqGetSettings.Context(), user3))
	rrGetSettings := httptest.NewRecorder()
	mux.ServeHTTP(rrGetSettings, reqGetSettings)

	if rrGetSettings.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for GET settings, got %d", rrGetSettings.Code)
	}

	var siteSettings siteadmin.SiteAdminSettingsProto
	if err := proto.Unmarshal(rrGetSettings.Body.Bytes(), &siteSettings); err != nil {
		t.Fatalf("Failed to decode siteadmin settings: %v", err)
	}

	// 8. Site Admin: PUT /api/v1/siteadmin/settings (Protobuf)
	updateSettingsProto := &siteadmin.SiteAdminSettingsProto{
		CompanyDeletionGraceDays: 45,
	}
	updateSettingsPayload, _ := proto.Marshal(updateSettingsProto)
	reqPutSettings := httptest.NewRequest("PUT", "/api/v1/siteadmin/settings", bytes.NewReader(updateSettingsPayload))
	reqPutSettings = reqPutSettings.WithContext(users.WithUser(reqPutSettings.Context(), user3))
	rrPutSettings := httptest.NewRecorder()
	mux.ServeHTTP(rrPutSettings, reqPutSettings)

	if rrPutSettings.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for PUT settings, got %d", rrPutSettings.Code)
	}

	if adminClient.GetCompanyDeletionGraceDays() != 45 {
		t.Errorf("Expected grace days 45, got %d", adminClient.GetCompanyDeletionGraceDays())
	}
}
