package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"bokforing/accounting"
	"bokforing/banking"
	"bokforing/companies"
	"bokforing/skattekonto"
	"bokforing/users"
)

type fakeSkattekontoClient struct {
	authURL     string
	tokenResp   *skattekonto.TokenResponse
	tokenErr    error
	txResp      *skattekonto.TransactionsResponse
	txErr       error
	lastDatum   string
	lastOmfragad string
}

func (f *fakeSkattekontoClient) BuildAuthorizeURL(state string) (string, error) {
	return f.authURL + "?state=" + url.QueryEscape(state), nil
}

func (f *fakeSkattekontoClient) ExchangeCode(ctx context.Context, code string) (*skattekonto.TokenResponse, error) {
	if f.tokenErr != nil {
		return nil, f.tokenErr
	}
	return f.tokenResp, nil
}

func (f *fakeSkattekontoClient) FetchTransactions(ctx context.Context, accessToken string, omfragad string, datumFrom string) (*skattekonto.TransactionsResponse, error) {
	f.lastOmfragad = omfragad
	f.lastDatum = datumFrom
	if f.txErr != nil {
		return nil, f.txErr
	}
	return f.txResp, nil
}

func setupSkattekontoAPITest(t *testing.T, compType companies.CompanyProtoRow_CompanyType, legalID string, with1630 bool) (*users.User, string) {
	t.Helper()
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID, err := companies.CreateCompany(context.Background(), "Skatte Test AB", legalID, compType)
	if err != nil {
		t.Fatalf("CreateCompany failed: %v", err)
	}
	compIDStr := fmt.Sprintf("%d", compID)

	user := &users.User{
		ID:    "user-skv-1",
		Email: "skv@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	_ = users.GetUsersClient().AddUser(user.Email, user.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), user.ID, compID, users.RoleAdmin)

	if with1630 {
		ac, err := accounting.GetAccountingClient(context.Background(), compIDStr)
		if err != nil {
			t.Fatalf("GetAccountingClient failed: %v", err)
		}
		if err := ac.SetAccount(context.Background(), accounting.NewAccount(1630, "Skattekonto", "Skattekonto"), user.ID); err != nil {
			t.Fatalf("SetAccount 1630 failed: %v", err)
		}
	} else {
		ac, err := accounting.GetAccountingClient(context.Background(), compIDStr)
		if err != nil {
			t.Fatalf("GetAccountingClient failed: %v", err)
		}
		if ac.GetAccountByNumber(1630) != nil {
			if err := ac.SetAccountDisabled(context.Background(), 1630, true); err != nil {
				t.Fatalf("SetAccountDisabled 1630 failed: %v", err)
			}
		}
	}
	return user, compIDStr
}

func TestSkattekontoAuthorizeAndCallback(t *testing.T) {
	t.Setenv("APP_URL", "https://app.example.com")
	t.Setenv("API_URL", "https://api.example.com")
	t.Setenv(skattekonto.EnvSkatteverketEnv, "test")
	t.Setenv(skattekonto.EnvSkatteverketClientID, "")
	t.Setenv(skattekonto.EnvSkatteverketClientSecret, "")
	t.Setenv(skattekonto.EnvSkatteverketAPIGWClientID, "")
	t.Setenv(skattekonto.EnvSkatteverketAPIGWClientSecret, "")

	const secret = "test-state-secret"
	fake := &fakeSkattekontoClient{
		authURL: "https://peroauth2.test.skatteverket.se/oauth2/v1/per/authorize",
		tokenResp: &skattekonto.TokenResponse{
			AccessToken: "tok-ok",
			ExpiresIn:   300,
		},
	}
	amt := int64(-4200)
	fake.txResp = &skattekonto.TransactionsResponse{
		TidigareTransaktioner: []skattekonto.Transaction{
			{
				Transaktionsidentitet: json.RawMessage(`"1001"`),
				Transaktionsdatum:     "2026-06-12",
				Ranteberakningsdatum:  "2026-06-12",
				Transaktionstext:      "Moms",
				BeloppSkatteverket:    &amt,
			},
		},
		KommandeTransaktioner: []skattekonto.Transaction{
			{
				Transaktionsdatum:  "2026-07-12",
				Transaktionstext:   "Kommande",
				BeloppSkatteverket: &amt,
			},
		},
	}
	SetSkattekontoClientFactoryForTest(func(cfg skattekonto.Config) skattekonto.Client {
		return fake
	})
	defer SetSkattekontoClientFactoryForTest(nil)

	mux := http.NewServeMux()
	HandleSkattekontoRoutes(mux, func(next http.Handler) http.Handler { return next }, secret)

	// 1. Unconfigured credentials -> 503
	user, compID := setupSkattekontoAPITest(t, companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED, "556036-0793", true)
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/companies/%s/skattekonto/authorize", compID), nil)
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when unconfigured, got %d", rr.Code)
	}

	// 1b. Only OAuth2 pair configured (APIgw missing) -> 503
	t.Setenv(skattekonto.EnvSkatteverketClientID, "cid")
	t.Setenv(skattekonto.EnvSkatteverketClientSecret, "csec")
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/companies/%s/skattekonto/authorize", compID), nil)
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when APIgw credentials missing, got %d", rr.Code)
	}

	// Enable both OAuth2 and APIgw credentials for remaining checks
	t.Setenv(skattekonto.EnvSkatteverketAPIGWClientID, "apigw-cid")
	t.Setenv(skattekonto.EnvSkatteverketAPIGWClientSecret, "apigw-csec")

	// 2. Private company -> 422
	privUser, privCompID := setupSkattekontoAPITest(t, companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE, "556036-0793", true)
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/companies/%s/skattekonto/authorize", privCompID), nil)
	req = req.WithContext(users.WithUser(req.Context(), privUser))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for private company, got %d", rr.Code)
	}

	// 3. Missing orgnr -> 422
	noOrgUser, noOrgCompID := setupSkattekontoAPITest(t, companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED, "", true)
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/companies/%s/skattekonto/authorize", noOrgCompID), nil)
	req = req.WithContext(users.WithUser(req.Context(), noOrgUser))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for missing orgnr, got %d", rr.Code)
	}

	// 4. Missing 1630 -> 422
	no1630User, no1630CompID := setupSkattekontoAPITest(t, companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED, "556036-0793", false)
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/companies/%s/skattekonto/authorize", no1630CompID), nil)
	req = req.WithContext(users.WithUser(req.Context(), no1630User))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for missing 1630, got %d", rr.Code)
	}

	// 5. Valid corporation -> 200 with authorize_url
	user, compID = setupSkattekontoAPITest(t, companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED, "556036-0793", true)
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/companies/%s/skattekonto/authorize", compID), nil)
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rr.Code, rr.Body.String())
	}
	var authResp map[string]string
	_ = json.Unmarshal(rr.Body.Bytes(), &authResp)
	parsed, err := url.Parse(authResp["authorize_url"])
	if err != nil || parsed.Query().Get("state") == "" {
		t.Fatalf("unexpected authorize_url: %q (%v)", authResp["authorize_url"], err)
	}
	validState := parsed.Query().Get("state")

	// 6. Callback with invalid state -> redirects to /app/companies with invalid_state
	req = httptest.NewRequest(http.MethodGet, "/api/v1/skattekonto/callback?state=bad&code=abc", nil)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", rr.Code)
	}
	loc, _ := url.Parse(rr.Header().Get("Location"))
	if loc.Path != "/app/companies" || loc.Query().Get("skattekonto_error") != "invalid_state" {
		t.Fatalf("unexpected invalid state redirect: %s", rr.Header().Get("Location"))
	}

	// 7. Callback with access_denied -> cancelled
	req = httptest.NewRequest(http.MethodGet, "/api/v1/skattekonto/callback?state="+url.QueryEscape(validState)+"&error=access_denied", nil)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	loc, _ = url.Parse(rr.Header().Get("Location"))
	if loc.Path != fmt.Sprintf("/app/%s/inbox", compID) || loc.Query().Get("skattekonto_status") != "cancelled" {
		t.Fatalf("unexpected cancelled redirect: %s", rr.Header().Get("Location"))
	}

	// 8. Valid callback -> imports settled tx into auto-created 1630 bank account
	req = httptest.NewRequest(http.MethodGet, "/api/v1/skattekonto/callback?state="+url.QueryEscape(validState)+"&code=good-code", nil)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", rr.Code)
	}
	loc, _ = url.Parse(rr.Header().Get("Location"))
	if loc.Query().Get("skattekonto_status") != "ok" || loc.Query().Get("skattekonto_imported") != "1" || loc.Query().Get("skattekonto_skipped") != "0" {
		t.Fatalf("unexpected success redirect: %s", rr.Header().Get("Location"))
	}

	bc, err := banking.GetBankingClient(context.Background(), compID)
	if err != nil {
		t.Fatalf("GetBankingClient failed: %v", err)
	}
	accs := bc.GetAccounts()
	if len(accs) != 1 || accs[0].AccountingAccountNumber != 1630 || len(accs[0].Transactions) != 1 {
		t.Fatalf("unexpected banking accounts after import: %+v", accs)
	}
	if accs[0].Transactions[0].Amount != -420000 || accs[0].Transactions[0].BankTransactionId != "1001" {
		t.Fatalf("unexpected imported transaction: %+v", accs[0].Transactions[0])
	}

	// 9. Re-run callback -> duplicate skipped
	state2, _ := skattekonto.SignState(secret, compID, user.ID, time.Now())
	req = httptest.NewRequest(http.MethodGet, "/api/v1/skattekonto/callback?state="+url.QueryEscape(state2)+"&code=good-code-2", nil)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	loc, _ = url.Parse(rr.Header().Get("Location"))
	if loc.Query().Get("skattekonto_status") != "ok" || loc.Query().Get("skattekonto_imported") != "0" || loc.Query().Get("skattekonto_skipped") != "1" {
		t.Fatalf("unexpected dedup redirect: %s", rr.Header().Get("Location"))
	}
}
