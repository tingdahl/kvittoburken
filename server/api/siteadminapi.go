package api

import (
	"errors"
	"log/slog"
	"net/http"

	"bokforing/common"
	"bokforing/siteadmin"
	"bokforing/users"

	"github.com/tingdahl/goutils/httputil"

	"google.golang.org/protobuf/proto"
)

func HandleSiteAdminRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// Company billing and receipt view/download (accessible to company members)
	mux.Handle("GET /api/v1/companies/{compid}/billing", middleware(http.HandlerFunc(handleGetCompanyBilling)))
	mux.Handle("GET /api/v1/companies/{compid}/billing/receipts/{receiptid}/download", middleware(http.HandlerFunc(handleDownloadReceiptPDF)))

	// Global Site Admin routes (accessible only to site admins)
	mux.Handle("GET /api/v1/siteadmin/settings", middleware(http.HandlerFunc(handleGetSiteAdminSettings)))
	mux.Handle("PUT /api/v1/siteadmin/settings", middleware(http.HandlerFunc(handleUpdateSiteAdminSettings)))
	mux.Handle("GET /api/v1/siteadmin/companies", middleware(http.HandlerFunc(handleListAllCompaniesBilling)))
	mux.Handle("PUT /api/v1/siteadmin/companies/{compid}/license", middleware(http.HandlerFunc(handleUpdateCompanyLicense)))
	mux.Handle("POST /api/v1/siteadmin/companies/{compid}/receipts", middleware(http.HandlerFunc(handleAddCompanyReceipt)))
}

func requireSiteAdmin(w http.ResponseWriter, r *http.Request) (*users.User, bool) {
	user := users.GetUser(r.Context())
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return nil, false
	}
	if !user.IsSiteAdmin() {
		http.Error(w, "Forbidden: Site admin privileges required", http.StatusForbidden)
		return nil, false
	}
	return user, true
}

func writeProtoResponse(w http.ResponseWriter, status int, msg proto.Message) {
	data, err := proto.Marshal(msg)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func handleGetCompanyBilling(w http.ResponseWriter, r *http.Request) {
	user := users.GetUser(r.Context())
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	compID, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}

	if !user.MayReadCompany(compID) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	settings := siteadmin.GetSiteAdminClient().GetCompanyAdminSettings(compID)
	writeProtoResponse(w, http.StatusOK, settings)
}

func handleDownloadReceiptPDF(w http.ResponseWriter, r *http.Request) {
	user := users.GetUser(r.Context())
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	compID, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}

	if !user.MayReadCompany(compID) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	receiptID := httputil.GetRouteParam(r, receiptIdRouteParam)
	if receiptID == "" {
		http.Error(w, "Missing receipt ID", http.StatusBadRequest)
		return
	}

	receipt := siteadmin.GetSiteAdminClient().GetReceipt(compID, receiptID)
	if receipt == nil || receipt.ReceiptFileId <= 0 {
		http.Error(w, common.ReceiptNotFoundError, http.StatusNotFound)
		return
	}

	_ = httputil.ServeSignedURL(w, r, nil, siteadmin.ReceiptRawObjectName(receipt.ReceiptFileId), httputil.DefaultSignedURLValiditySeconds)
}

func handleGetSiteAdminSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSiteAdmin(w, r); !ok {
		return
	}

	settings := siteadmin.GetSiteAdminClient().GetGlobalSettings()
	writeProtoResponse(w, http.StatusOK, settings)
}

func handleUpdateSiteAdminSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := requireSiteAdmin(w, r)
	if !ok {
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req siteadmin.SiteAdminSettingsProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	updated, err := siteadmin.GetSiteAdminClient().SetGlobalSettings(r.Context(), &req, user.ID)
	if err != nil {
		if errors.Is(err, siteadmin.ErrInvalidGraceDays) || errors.Is(err, siteadmin.ErrNilSettings) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	writeProtoResponse(w, http.StatusOK, updated)
}

func handleListAllCompaniesBilling(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSiteAdmin(w, r); !ok {
		return
	}

	client := siteadmin.GetSiteAdminClient()
	resp := &siteadmin.SiteAdminProto{
		Settings:  client.GetGlobalSettings(),
		Companies: client.GetAllCompanySettings(),
	}

	writeProtoResponse(w, http.StatusOK, resp)
}

func handleUpdateCompanyLicense(w http.ResponseWriter, r *http.Request) {
	user, ok := requireSiteAdmin(w, r)
	if !ok {
		return
	}

	compID, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req siteadmin.CompanyAdminSettingsProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	updated, err := siteadmin.GetSiteAdminClient().SetPaidUntil(r.Context(), compID, req.PaidUntilDateid, user.ID)
	if err != nil {
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	writeProtoResponse(w, http.StatusOK, updated)
}

func handleAddCompanyReceipt(w http.ResponseWriter, r *http.Request) {
	user, ok := requireSiteAdmin(w, r)
	if !ok {
		return
	}

	compID, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, 15<<20) // 15 MB max
	if err != nil {
		return
	}

	var req siteadmin.AddReceiptRequestProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	saved, err := siteadmin.GetSiteAdminClient().AddReceipt(r.Context(), compID, &req, user.ID)
	if err != nil {
		if errors.Is(err, siteadmin.ErrNilReceipt) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	writeProtoResponse(w, http.StatusCreated, saved)
}
