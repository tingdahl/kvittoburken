package skattekonto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	defaultHTTPTimeout      = 60 * time.Second
	maxResponseBodyBytes    = 16 * 1024 * 1024
	maxLoggedErrorBodyBytes = 1024
	headerCorrelationID     = "SKV-client_correlationid"
	headerClientID          = "client_id"
	headerClientSecret      = "client_secret"
	headerAccept            = "Accept"
	headerAuthorization     = "Authorization"
	headerContentType       = "Content-Type"
	contentTypeJSON         = "application/json"
	contentTypeFormURLEnc   = "application/x-www-form-urlencoded"
)

var (
	ErrNotConfigured            = errors.New("skatteverket API credentials are not configured")
	ErrInvalidOrgNr             = errors.New("invalid swedish corporation organisationsnummer")
	ErrUnauthorized             = errors.New("unauthorized to access skattekonto")
	ErrNoSkattekonto            = errors.New("no registered skattekonto found")
	ErrSkattekontoClosed        = errors.New("skattekonto is closed")
	ErrUpstream                 = errors.New("skatteverket upstream error")
	ErrNotCorporation           = errors.New("skattekonto import is only supported for corporations")
	ErrMissingAccountingAccount = errors.New("accounting account 1630 is missing or disabled")
)

// Client defines the interface for interacting with Skatteverket's OAuth2 and Skattekonto v2 API.
type Client interface {
	BuildAuthorizeURL(state string) (string, error)
	ExchangeCode(ctx context.Context, code string) (*TokenResponse, error)
	FetchTransactions(ctx context.Context, accessToken string, omfragad string, datumFrom string) (*TransactionsResponse, error)
}

// TokenResponse represents Skatteverket's OAuth2 token response.
type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
	Scope       string `json:"scope"`
}

// TransactionsResponse represents the response from Skattekonto Partner API v2.1 transaktioner.
type TransactionsResponse struct {
	NastaAvstamningsdatum string        `json:"nastaAvstamningsdatum"`
	SenastUppdaterad      string        `json:"senastUppdaterad"`
	Informationstext      []string      `json:"informationstext"`
	OcrNummer             string        `json:"ocrNummer"`
	DatumFrom             string        `json:"datumFrom"`
	TidigareTransaktioner []Transaction `json:"tidigareTransaktioner"`
	KommandeTransaktioner []Transaction `json:"kommandeTransaktioner"`
	Felkod                int           `json:"felkod"`
	Felmeddelande         string        `json:"felmeddelande"`
}

// Transaction represents a single settled or upcoming Skattekonto transaction.
type Transaction struct {
	Transaktionsidentitet json.RawMessage `json:"transaktionsidentitet"`
	Transaktionsdatum     string          `json:"transaktionsdatum"`
	Ranteberakningsdatum  string          `json:"ranteberakningsdatum"`
	Transaktionstext      string          `json:"transaktionstext"`
	BeloppSkatteverket    *int64          `json:"beloppSkatteverket"`
	BeloppKronofogden     *int64          `json:"beloppKronofogden"`
}

// TransactionIDString parses transaktionsidentitet whether Skatteverket encodes it as a JSON string or number.
func (t Transaction) TransactionIDString() string {
	raw := strings.TrimSpace(string(t.Transaktionsidentitet))
	if raw == "" || raw == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(t.Transaktionsidentitet, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return raw
}

// HTTPClient is the production implementation of Client.
type HTTPClient struct {
	cfg        Config
	httpClient *http.Client
}

// NewHTTPClient creates a new HTTPClient with the 60s timeout specified by Skatteverket.
func NewHTTPClient(cfg Config) *HTTPClient {
	return &HTTPClient{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: defaultHTTPTimeout,
		},
	}
}

// BuildAuthorizeURL constructs the OAuth2 Authorization Code Grant URL for BankID consent.
func (c *HTTPClient) BuildAuthorizeURL(state string) (string, error) {
	if !c.cfg.IsConfigured() {
		return "", ErrNotConfigured
	}
	u, err := url.Parse(strings.TrimRight(c.cfg.OAuthBaseURL, "/") + "/authorize")
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("client_id", c.cfg.ClientID)
	q.Set("response_type", "code")
	q.Set("redirect_uri", c.cfg.RedirectURI)
	q.Set("scope", ScopeSkattekonto)
	q.Set("state", state)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// ExchangeCode exchanges an OAuth2 authorization code for an access token.
func (c *HTTPClient) ExchangeCode(ctx context.Context, code string) (*TokenResponse, error) {
	if !c.cfg.IsConfigured() {
		return nil, ErrNotConfigured
	}
	endpoint := strings.TrimRight(c.cfg.OAuthBaseURL, "/") + "/token"
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", c.cfg.RedirectURI)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerContentType, contentTypeFormURLEnc)
	req.Header.Set(headerAccept, contentTypeJSON)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		slog.WarnContext(ctx, "Skatteverket token exchange request failed",
			"env", c.cfg.Env,
			"endpoint", endpoint,
			"error", err,
		)
		return nil, fmt.Errorf("%w: token exchange request failed", ErrUpstream)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: failed to read token response", ErrUpstream)
	}
	if resp.StatusCode != http.StatusOK {
		slog.WarnContext(ctx, "Skatteverket token endpoint error response",
			"env", c.cfg.Env,
			"endpoint", endpoint,
			"status", resp.StatusCode,
			"body", truncateBodyForLog(body),
		)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: token endpoint returned HTTP %d", ErrUpstream, resp.StatusCode)
	}

	var tokenResp TokenResponse
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return nil, fmt.Errorf("%w: invalid token JSON response", ErrUpstream)
	}
	if tokenResp.AccessToken == "" {
		return nil, fmt.Errorf("%w: empty access_token in response", ErrUpstream)
	}
	return &tokenResp, nil
}

// FetchTransactions calls Skattekonto v2 transaktioner for the given 12-digit omfragad.
func (c *HTTPClient) FetchTransactions(ctx context.Context, accessToken string, omfragad string, datumFrom string) (*TransactionsResponse, error) {
	if !c.cfg.IsConfigured() {
		return nil, ErrNotConfigured
	}
	if accessToken == "" {
		return nil, ErrUnauthorized
	}
	endpoint := fmt.Sprintf("%s/skattekonton/%s/transaktioner", strings.TrimRight(c.cfg.APIBaseURL, "/"), url.PathEscape(omfragad))
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	if datumFrom != "" {
		q := u.Query()
		q.Set("datumFrom", datumFrom)
		u.RawQuery = q.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	correlationID := uuid.NewString()
	req.Header.Set(headerAccept, contentTypeJSON)
	req.Header.Set(headerAuthorization, "Bearer "+accessToken)
	req.Header.Set(headerClientID, c.cfg.APIGWClientID)
	req.Header.Set(headerClientSecret, c.cfg.APIGWClientSecret)
	req.Header.Set(headerCorrelationID, correlationID)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		slog.WarnContext(ctx, "Skatteverket transactions request failed",
			"env", c.cfg.Env,
			"endpoint", u.String(),
			"correlationId", correlationID,
			"error", err,
		)
		return nil, fmt.Errorf("%w: transactions request failed", ErrUpstream)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: failed to read transactions response", ErrUpstream)
	}

	var txResp TransactionsResponse
	parseErr := json.Unmarshal(body, &txResp)

	if resp.StatusCode != http.StatusOK || (parseErr == nil && txResp.Felkod != 0) || parseErr != nil {
		slog.WarnContext(ctx, "Skatteverket transactions API error response",
			"env", c.cfg.Env,
			"endpoint", u.String(),
			"correlationId", correlationID,
			"status", resp.StatusCode,
			"felkod", txResp.Felkod,
			"body", truncateBodyForLog(body),
		)
	}

	if parseErr == nil && txResp.Felkod != 0 {
		return nil, mapFelkodError(txResp.Felkod, txResp.Felmeddelande)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, mapHTTPStatusError(resp.StatusCode)
	}
	if parseErr != nil {
		return nil, fmt.Errorf("%w: invalid transactions JSON response", ErrUpstream)
	}
	return &txResp, nil
}

func mapFelkodError(felkod int, msg string) error {
	switch felkod {
	case 1:
		return fmt.Errorf("%w: %s", ErrInvalidOrgNr, msg)
	case 2:
		return fmt.Errorf("%w: invalid date: %s", ErrUpstream, msg)
	case 3:
		return fmt.Errorf("%w: %s", ErrNoSkattekonto, msg)
	case 4:
		return fmt.Errorf("%w: %s", ErrUpstream, msg)
	case 5:
		return fmt.Errorf("%w: %s", ErrSkattekontoClosed, msg)
	case 6:
		return fmt.Errorf("%w: %s", ErrUnauthorized, msg)
	default:
		return fmt.Errorf("%w: felkod %d: %s", ErrUpstream, felkod, msg)
	}
}

func mapHTTPStatusError(status int) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrUnauthorized
	case http.StatusNotFound:
		return ErrNoSkattekonto
	default:
		return fmt.Errorf("%w: transactions endpoint returned HTTP %d", ErrUpstream, status)
	}
}

func truncateBodyForLog(body []byte) string {
	s := strings.TrimSpace(string(body))
	if len(s) > maxLoggedErrorBodyBytes {
		return s[:maxLoggedErrorBodyBytes] + "..."
	}
	return s
}
