package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bokforing/common"
	"bokforing/skattekonto"
	"bokforing/users"
)

var (
	skattekontoClientFactory = func(cfg skattekonto.Config) skattekonto.Client {
		return skattekonto.NewHTTPClient(cfg)
	}
	skattekontoNow = time.Now
)

// SetSkattekontoClientFactoryForTest overrides the Skatteverket client factory in tests.
// Pass nil to restore the default HTTP client factory.
func SetSkattekontoClientFactoryForTest(factory func(cfg skattekonto.Config) skattekonto.Client) {
	if factory == nil {
		skattekontoClientFactory = func(cfg skattekonto.Config) skattekonto.Client {
			return skattekonto.NewHTTPClient(cfg)
		}
		return
	}
	skattekontoClientFactory = factory
}

// HandleSkattekontoRoutes registers Skatteverket Skattekonto OAuth2 authorize and callback endpoints.
func HandleSkattekontoRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler, stateSecret string) {
	mux.Handle("POST /api/v1/companies/{compid}/skattekonto/authorize", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handleSkattekontoAuthorize(w, r, stateSecret)
	})))

	mux.HandleFunc("GET /api/v1/skattekonto/callback", func(w http.ResponseWriter, r *http.Request) {
		handleSkattekontoCallback(w, r, stateSecret)
	})
}

func handleSkattekontoAuthorize(w http.ResponseWriter, r *http.Request, stateSecret string) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}

	cfg := skattekonto.LoadConfig()
	if !cfg.IsConfigured() {
		http.Error(w, "Skatteverket API credentials are not configured", http.StatusServiceUnavailable)
		return
	}

	if _, _, err := skattekonto.ValidateCompanyPrerequisites(r.Context(), compid); err != nil {
		writeSkattekontoValidationError(w, err)
		return
	}

	state, err := skattekonto.SignState(stateSecret, compid, userid, skattekontoNow())
	if err != nil {
		slog.ErrorContext(r.Context(), "Failed to sign skattekonto OAuth state", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	client := skattekontoClientFactory(cfg)
	authorizeURL, err := client.BuildAuthorizeURL(state)
	if err != nil {
		slog.ErrorContext(r.Context(), "Failed to build skattekonto authorize URL", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"authorize_url": authorizeURL,
	})
}

func handleSkattekontoCallback(w http.ResponseWriter, r *http.Request, stateSecret string) {
	appURL := strings.TrimRight(strings.TrimSpace(common.Config().GetConfigString("APP_URL")), "/")
	q := r.URL.Query()
	state := q.Get("state")

	payload, err := skattekonto.VerifyState(stateSecret, state, skattekontoNow())
	if err != nil {
		http.Redirect(w, r, companiesRedirectURL(appURL, url.Values{
			"skattekonto_status": {"error"},
			"skattekonto_error":  {"invalid_state"},
		}), http.StatusFound)
		return
	}

	compID := payload.CompanyID
	oauthErr := q.Get("error")
	code := q.Get("code")
	if oauthErr != "" || code == "" {
		params := url.Values{}
		if oauthErr == "access_denied" {
			params.Set("skattekonto_status", "cancelled")
		} else {
			params.Set("skattekonto_status", "error")
			params.Set("skattekonto_error", "auth_failed")
		}
		http.Redirect(w, r, inboxRedirectURL(appURL, compID, params), http.StatusFound)
		return
	}

	compIDInt, err := strconv.ParseInt(compID, 10, 64)
	if err != nil {
		http.Redirect(w, r, companiesRedirectURL(appURL, url.Values{
			"skattekonto_status": {"error"},
			"skattekonto_error":  {"invalid_state"},
		}), http.StatusFound)
		return
	}

	usersClient := users.GetUsersClient()
	var user *users.User
	if usersClient != nil {
		user = usersClient.GetUserByID(payload.UserID)
	}
	if user == nil || !user.MayWriteCompany(compIDInt) {
		http.Redirect(w, r, inboxRedirectURL(appURL, compID, url.Values{
			"skattekonto_status": {"error"},
			"skattekonto_error":  {"unauthorized"},
		}), http.StatusFound)
		return
	}

	allowed, accessErr := GetAccessChecker().CanWriteCompany(r.Context(), user, compIDInt)
	if accessErr != nil || !allowed {
		http.Redirect(w, r, inboxRedirectURL(appURL, compID, url.Values{
			"skattekonto_status": {"error"},
			"skattekonto_error":  {"unauthorized"},
		}), http.StatusFound)
		return
	}

	cfg := skattekonto.LoadConfig()
	if !cfg.IsConfigured() {
		http.Redirect(w, r, inboxRedirectURL(appURL, compID, url.Values{
			"skattekonto_status": {"error"},
			"skattekonto_error":  {"not_configured"},
		}), http.StatusFound)
		return
	}

	client := skattekontoClientFactory(cfg)
	tokenResp, err := client.ExchangeCode(r.Context(), code)
	if err != nil {
		slog.WarnContext(r.Context(), "Skattekonto token exchange failed", "companyId", compID, "error", err)
		http.Redirect(w, r, inboxRedirectURL(appURL, compID, url.Values{
			"skattekonto_status": {"error"},
			"skattekonto_error":  {mapSkattekontoRedirectError(err)},
		}), http.StatusFound)
		return
	}

	svc := &skattekonto.Service{
		Config:      cfg,
		Client:      client,
		StateSecret: stateSecret,
		Now:         skattekontoNow,
	}
	result, err := svc.ImportForCompany(r.Context(), compID, user.ID, tokenResp.AccessToken)
	// Discard access token immediately after fetch.
	tokenResp.AccessToken = ""
	if err != nil {
		slog.WarnContext(r.Context(), "Skattekonto import failed", "companyId", compID, "error", err)
		http.Redirect(w, r, inboxRedirectURL(appURL, compID, url.Values{
			"skattekonto_status": {"error"},
			"skattekonto_error":  {mapSkattekontoRedirectError(err)},
		}), http.StatusFound)
		return
	}

	http.Redirect(w, r, inboxRedirectURL(appURL, compID, url.Values{
		"skattekonto_status":   {"ok"},
		"skattekonto_imported": {strconv.Itoa(result.Imported)},
		"skattekonto_skipped":  {strconv.Itoa(result.Skipped)},
	}), http.StatusFound)
}

func writeSkattekontoValidationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, skattekonto.ErrNotCorporation):
		WriteValidationError(w, "ERROR_SKATTEKONTO_NOT_CORPORATION", err.Error())
	case errors.Is(err, skattekonto.ErrInvalidOrgNr):
		WriteValidationError(w, "SKATTEKONTO_ERROR_INVALID_ORG_NR", err.Error())
	case errors.Is(err, skattekonto.ErrMissingAccountingAccount):
		WriteValidationError(w, "SKATTEKONTO_DISABLED_NO_1630", err.Error())
	default:
		slog.Error("Skattekonto prerequisite check failed", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
	}
}

func mapSkattekontoRedirectError(err error) string {
	switch {
	case errors.Is(err, skattekonto.ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, skattekonto.ErrNoSkattekonto):
		return "not_found"
	case errors.Is(err, skattekonto.ErrSkattekontoClosed):
		return "closed"
	case errors.Is(err, skattekonto.ErrInvalidOrgNr):
		return "invalid_org_nr"
	case errors.Is(err, skattekonto.ErrMissingAccountingAccount):
		return "missing_1630"
	default:
		return "upstream"
	}
}

func inboxRedirectURL(appURL, compID string, params url.Values) string {
	base := appURL + "/app/" + url.PathEscape(compID) + "/inbox"
	if len(params) == 0 {
		return base
	}
	return base + "?" + params.Encode()
}

func companiesRedirectURL(appURL string, params url.Values) string {
	base := appURL + "/app/companies"
	if len(params) == 0 {
		return base
	}
	return base + "?" + params.Encode()
}
