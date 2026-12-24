package skattekonto

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"bokforing/accounting"
	"bokforing/banking"
)

func TestLoadConfig(t *testing.T) {
	t.Setenv(EnvSkatteverketEnv, "")
	t.Setenv(EnvSkatteverketClientID, "")
	t.Setenv(EnvSkatteverketClientSecret, "")
	t.Setenv(EnvSkatteverketAPIGWClientID, "")
	t.Setenv(EnvSkatteverketAPIGWClientSecret, "")
	t.Setenv("API_URL", "https://api.example.com/")
	t.Setenv("APP_URL", "https://app.example.com")

	cfg := LoadConfig()
	if cfg.Env != EnvTest {
		t.Fatalf("expected default env test, got %q", cfg.Env)
	}
	if cfg.IsConfigured() {
		t.Fatal("expected IsConfigured false when credentials missing")
	}
	if cfg.OAuthBaseURL != oauthBaseURLTest || cfg.APIBaseURL != apiBaseURLTest {
		t.Fatalf("unexpected test URLs: oauth=%s api=%s", cfg.OAuthBaseURL, cfg.APIBaseURL)
	}
	if cfg.RedirectURI != "https://api.example.com"+CallbackPath {
		t.Fatalf("unexpected redirect URI: %s", cfg.RedirectURI)
	}

	// Only OAuth2 pair set -> still not configured
	t.Setenv(EnvSkatteverketClientID, "cid")
	t.Setenv(EnvSkatteverketClientSecret, "csecret")
	if LoadConfig().IsConfigured() {
		t.Fatal("expected IsConfigured false when APIgw credentials missing")
	}

	// Only APIgw pair set -> still not configured
	t.Setenv(EnvSkatteverketClientID, "")
	t.Setenv(EnvSkatteverketClientSecret, "")
	t.Setenv(EnvSkatteverketAPIGWClientID, "apigw-cid")
	t.Setenv(EnvSkatteverketAPIGWClientSecret, "apigw-csecret")
	if LoadConfig().IsConfigured() {
		t.Fatal("expected IsConfigured false when OAuth2 credentials missing")
	}

	t.Setenv(EnvSkatteverketEnv, "prod")
	t.Setenv(EnvSkatteverketClientID, "cid")
	t.Setenv(EnvSkatteverketClientSecret, "csecret")
	t.Setenv(EnvSkatteverketAPIGWClientID, "apigw-cid")
	t.Setenv(EnvSkatteverketAPIGWClientSecret, "apigw-csecret")
	cfg = LoadConfig()
	if !cfg.IsConfigured() {
		t.Fatal("expected IsConfigured true when both OAuth2 and APIgw credentials are set")
	}
	if cfg.ClientID != "cid" || cfg.ClientSecret != "csecret" || cfg.APIGWClientID != "apigw-cid" || cfg.APIGWClientSecret != "apigw-csecret" {
		t.Fatalf("unexpected loaded credentials: %+v", cfg)
	}
	if cfg.OAuthBaseURL != oauthBaseURLProd || cfg.APIBaseURL != apiBaseURLProd {
		t.Fatalf("unexpected prod URLs: oauth=%s api=%s", cfg.OAuthBaseURL, cfg.APIBaseURL)
	}

	t.Setenv(EnvSkatteverketEnv, "mockup")
	cfg = LoadConfig()
	if cfg.OAuthBaseURL != oauthBaseURLTest || cfg.APIBaseURL != apiBaseURLMockup {
		t.Fatalf("unexpected mockup URLs: oauth=%s api=%s", cfg.OAuthBaseURL, cfg.APIBaseURL)
	}
}

func TestNormalizeCorporationOrgNr(t *testing.T) {
	cases := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{"556036-0793", "165560360793", false},
		{"5560360793", "165560360793", false},
		{" 556036 - 0793 ", "165560360793", false},
		{"165560360793", "165560360793", false},
		{"16556036-0793", "165560360793", false},
		{"556036-0794", "", true},   // bad Luhn
		{"195560360793", "", true},  // wrong century prefix
		{"556036079", "", true},     // too short
		{"556036-079A", "", true},   // non-digit
		{"", "", true},
	}

	for _, tc := range cases {
		got, err := NormalizeCorporationOrgNr(tc.input)
		if tc.wantErr {
			if !errors.Is(err, ErrInvalidOrgNr) {
				t.Errorf("NormalizeCorporationOrgNr(%q): expected ErrInvalidOrgNr, got %v (val=%q)", tc.input, err, got)
			}
		} else {
			if err != nil || got != tc.want {
				t.Errorf("NormalizeCorporationOrgNr(%q): got (%q, %v), want (%q, nil)", tc.input, got, err, tc.want)
			}
		}
	}
}

func TestSignAndVerifyState(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	state, err := SignState("super-secret", "12345", "user-1", now)
	if err != nil {
		t.Fatalf("SignState failed: %v", err)
	}

	payload, err := VerifyState("super-secret", state, now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("VerifyState failed: %v", err)
	}
	if payload.CompanyID != "12345" || payload.UserID != "user-1" {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	if _, err := VerifyState("wrong-secret", state, now); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState for wrong secret, got %v", err)
	}
	if _, err := VerifyState("super-secret", state+"x", now); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState for tampered state, got %v", err)
	}
	if _, err := VerifyState("super-secret", state, now.Add(StateTTL+time.Second)); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState for expired state, got %v", err)
	}
}

func TestHTTPClient(t *testing.T) {
	var capturedTokenForm url.Values
	var capturedHeaders http.Header
	var capturedPath, capturedQuery string
	felkodToReturn := 0
	statusToReturn := http.StatusOK

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth2/v1/per/token" {
			_ = r.ParseForm()
			capturedTokenForm = r.PostForm
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-123",
				"token_type":   "Bearer",
				"expires_in":   300,
			})
			return
		}
		capturedPath = r.URL.Path
		capturedQuery = r.URL.RawQuery
		capturedHeaders = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusToReturn)
		if felkodToReturn != 0 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"felkod":        felkodToReturn,
				"felmeddelande": "test error",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"nastaAvstamningsdatum": "2026-07-04",
			"senastUppdaterad":      "2026-06-15T10:00:00",
			"tidigareTransaktioner": []map[string]any{
				{
					"transaktionsidentitet": 987654,
					"transaktionsdatum":     "2026-06-12",
					"ranteberakningsdatum":  "2026-06-12",
					"transaktionstext":      "Moms",
					"beloppSkatteverket":    -12500,
				},
			},
			"kommandeTransaktioner": []map[string]any{
				{
					"transaktionsdatum":  "2026-07-12",
					"transaktionstext":   "Preliminärskatt",
					"beloppSkatteverket": -5000,
				},
			},
		})
	}))
	defer srv.Close()

	cfg := Config{
		Env:               EnvTest,
		ClientID:          "my-oauth-client-id",
		ClientSecret:      "my-oauth-client-secret",
		APIGWClientID:     "my-apigw-client-id",
		APIGWClientSecret: "my-apigw-client-secret",
		OAuthBaseURL:      srv.URL + "/oauth2/v1/per",
		APIBaseURL:        srv.URL + "/beskattning/skattekonto/v2",
		RedirectURI:       "https://app.example.com/api/v1/skattekonto/callback",
	}
	client := NewHTTPClient(cfg)

	authURL, err := client.BuildAuthorizeURL("state-abc")
	if err != nil {
		t.Fatalf("BuildAuthorizeURL failed: %v", err)
	}
	parsedAuth, _ := url.Parse(authURL)
	if parsedAuth.Query().Get("client_id") != "my-oauth-client-id" ||
		parsedAuth.Query().Get("response_type") != "code" ||
		parsedAuth.Query().Get("scope") != "ska" ||
		parsedAuth.Query().Get("scope") != ScopeSkattekonto ||
		parsedAuth.Query().Get("state") != "state-abc" ||
		parsedAuth.Query().Get("redirect_uri") != cfg.RedirectURI {
		t.Fatalf("unexpected authorize URL: %s", authURL)
	}

	tok, err := client.ExchangeCode(context.Background(), "code-xyz")
	if err != nil {
		t.Fatalf("ExchangeCode failed: %v", err)
	}
	if tok.AccessToken != "tok-123" {
		t.Fatalf("unexpected access token: %q", tok.AccessToken)
	}
	if capturedTokenForm.Get("grant_type") != "authorization_code" ||
		capturedTokenForm.Get("client_id") != "my-oauth-client-id" ||
		capturedTokenForm.Get("client_secret") != "my-oauth-client-secret" ||
		capturedTokenForm.Get("code") != "code-xyz" {
		t.Fatalf("unexpected token form: %v", capturedTokenForm)
	}

	resp, err := client.FetchTransactions(context.Background(), tok.AccessToken, "165560360793", "2026-01-01")
	if err != nil {
		t.Fatalf("FetchTransactions failed: %v", err)
	}
	if capturedPath != "/beskattning/skattekonto/v2/skattekonton/165560360793/transaktioner" {
		t.Fatalf("unexpected path: %s", capturedPath)
	}
	if capturedQuery != "datumFrom=2026-01-01" {
		t.Fatalf("unexpected query: %s", capturedQuery)
	}
	if capturedHeaders.Get(headerAuthorization) != "Bearer tok-123" ||
		capturedHeaders.Get(headerClientID) != "my-apigw-client-id" ||
		capturedHeaders.Get(headerClientSecret) != "my-apigw-client-secret" {
		t.Fatalf("missing or wrong APIgw headers: %v", capturedHeaders)
	}
	corrID := capturedHeaders.Get(headerCorrelationID)
	if corrID == "" || len(corrID) > 36 {
		t.Fatalf("invalid correlation id: %q", corrID)
	}
	if len(resp.TidigareTransaktioner) != 1 || resp.TidigareTransaktioner[0].TransactionIDString() != "987654" {
		t.Fatalf("unexpected tidigareTransaktioner: %+v", resp.TidigareTransaktioner)
	}

	// Felkod error mapping
	errorCases := []struct {
		felkod int
		status int
		want   error
	}{
		{1, http.StatusBadRequest, ErrInvalidOrgNr},
		{2, http.StatusBadRequest, ErrUpstream},
		{3, http.StatusNotFound, ErrNoSkattekonto},
		{4, http.StatusInternalServerError, ErrUpstream},
		{5, http.StatusServiceUnavailable, ErrSkattekontoClosed},
		{6, http.StatusForbidden, ErrUnauthorized},
	}
	for _, tc := range errorCases {
		felkodToReturn = tc.felkod
		statusToReturn = tc.status
		_, err := client.FetchTransactions(context.Background(), "tok-123", "165560360793", "")
		if !errors.Is(err, tc.want) {
			t.Errorf("felkod=%d status=%d: got %v, want %v", tc.felkod, tc.status, err, tc.want)
		}
	}

	// Bare HTTP 401/403 without felkod still map to ErrUnauthorized
	felkodToReturn = 0
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		statusToReturn = status
		_, err := client.FetchTransactions(context.Background(), "tok-123", "165560360793", "")
		if !errors.Is(err, ErrUnauthorized) {
			t.Errorf("bare status=%d: got %v, want %v", status, err, ErrUnauthorized)
		}
	}
}

func TestComputeStartDateAndConvertTransactions(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	// 1. Existing Skattekonto account with transactions -> uses max DateId
	acc := &banking.BankAccountProto{
		Transactions: []*banking.BankTransactionProto{
			{DateId: 20260301},
			{DateId: 20260512},
		},
	}
	if got := ComputeStartDate(acc, nil, now); got != "2026-05-12" {
		t.Fatalf("expected 2026-05-12, got %s", got)
	}

	// 2. No Skattekonto transactions -> falls back to Jan 1 of current year when no accounting client
	if got := ComputeStartDate(nil, nil, now); got != "2026-01-01" {
		t.Fatalf("expected 2026-01-01, got %s", got)
	}

	// 3. Clamp to 915 days back
	oldAcc := &banking.BankAccountProto{
		Transactions: []*banking.BankTransactionProto{
			{DateId: 20200101},
		},
	}
	wantClamp := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -MaxLookbackDays).Format("2006-01-02")
	if got := ComputeStartDate(oldAcc, nil, now); got != wantClamp {
		t.Fatalf("expected clamp %s, got %s", wantClamp, got)
	}

	// 4. ConvertTransactions ignores kommandeTransaktioner and converts whole SEK -> ören
	amt1 := int64(-1250)
	amt2 := int64(500)
	resp := &TransactionsResponse{
		TidigareTransaktioner: []Transaction{
			{
				Transaktionsidentitet: json.RawMessage(`"42"`),
				Transaktionsdatum:     "2026-06-12",
				Ranteberakningsdatum:  "2026-06-13",
				Transaktionstext:      "Moms",
				BeloppSkatteverket:    &amt1,
			},
			{
				Transaktionsidentitet: json.RawMessage(`43`),
				Transaktionsdatum:     "2026-06-14",
				Transaktionstext:      "Inbetalning",
				BeloppSkatteverket:    nil, // skipped
			},
		},
		KommandeTransaktioner: []Transaction{
			{
				Transaktionsidentitet: json.RawMessage(`"99"`),
				Transaktionsdatum:     "2026-07-12",
				Transaktionstext:      "Kommande",
				BeloppSkatteverket:    &amt2,
			},
		},
	}
	got := ConvertTransactions(resp, "165560360793")
	if len(got) != 1 {
		t.Fatalf("expected 1 converted tx, got %d", len(got))
	}
	tx := got[0]
	if tx.BankTransactionId != "42" || tx.DateId != 20260612 || tx.ValueDateId != 20260613 || tx.Amount != -125000 || tx.Text != "Moms" || strings.TrimSpace(tx.ImportHash) == "" {
		t.Fatalf("unexpected converted tx: %+v", tx)
	}

	// Ensure accounting import stays used if we ever verify with real accounting client
	_ = accounting.TimeToDateInt(now)
}

func TestTruncateBodyForLog(t *testing.T) {
	if got := truncateBodyForLog([]byte("  short error  \n")); got != "short error" {
		t.Fatalf("expected trimmed short body, got %q", got)
	}
	long := strings.Repeat("a", maxLoggedErrorBodyBytes+50)
	got := truncateBodyForLog([]byte("  " + long + "  "))
	want := strings.Repeat("a", maxLoggedErrorBodyBytes) + "..."
	if got != want {
		t.Fatalf("expected length %d ending in ..., got length %d", len(want), len(got))
	}
}
