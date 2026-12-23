package skattekonto

import (
	"strings"

	"bokforing/common"
)

const (
	EnvSkatteverketEnv               = "SKATTEVERKET_ENV"
	EnvSkatteverketClientID          = "SKATTEVERKET_CLIENT_ID"
	EnvSkatteverketClientSecret      = "SKATTEVERKET_CLIENT_SECRET"
	EnvSkatteverketAPIGWClientID     = "SKATTEVERKET_APIGW_CLIENT_ID"
	EnvSkatteverketAPIGWClientSecret = "SKATTEVERKET_APIGW_CLIENT_SECRET"

	EnvTest   = "test"
	EnvProd   = "prod"
	EnvMockup = "mockup"

	oauthBaseURLTest = "https://peroauth2.test.skatteverket.se/oauth2/v1/per"
	oauthBaseURLProd = "https://peroauth2.skatteverket.se/oauth2/v1/per"

	apiBaseURLTest   = "https://api.test.skatteverket.se/beskattning/skattekonto/v2"
	apiBaseURLMockup = "https://api.test.skatteverket.se/enkeltesttjanst/beskattning/skattekonto/v2"
	apiBaseURLProd   = "https://api.skatteverket.se/beskattning/skattekonto/v2"

	ScopeSkattekonto = "skattekonto"
	CallbackPath     = "/api/v1/skattekonto/callback"

	SkattekontoAccountingAccountNumber int32 = 1630

	DefaultBankName    = "Skatteverket"
	DefaultAccountName = "Skattekonto"
	DefaultCurrency    = "SEK"

	MaxLookbackDays = 915
)

// Config holds Skatteverket Skattekonto Partner API settings loaded from goutils config.
type Config struct {
	Env               string
	ClientID          string
	ClientSecret      string
	APIGWClientID     string
	APIGWClientSecret string
	OAuthBaseURL      string
	APIBaseURL        string
	RedirectURI       string
}

// LoadConfig reads Skatteverket settings through common.Config() and resolves environment URLs.
func LoadConfig() Config {
	cfgMgr := common.Config()
	env := strings.ToLower(strings.TrimSpace(cfgMgr.GetConfigString(EnvSkatteverketEnv)))
	clientID := strings.TrimSpace(cfgMgr.GetConfigString(EnvSkatteverketClientID))
	clientSecret := strings.TrimSpace(cfgMgr.GetConfigString(EnvSkatteverketClientSecret))
	apigwClientID := strings.TrimSpace(cfgMgr.GetConfigString(EnvSkatteverketAPIGWClientID))
	apigwClientSecret := strings.TrimSpace(cfgMgr.GetConfigString(EnvSkatteverketAPIGWClientSecret))

	var oauthBase, apiBase string
	switch env {
	case EnvProd:
		oauthBase = oauthBaseURLProd
		apiBase = apiBaseURLProd
	case EnvMockup:
		env = EnvMockup
		oauthBase = oauthBaseURLTest
		apiBase = apiBaseURLMockup
	default:
		env = EnvTest
		oauthBase = oauthBaseURLTest
		apiBase = apiBaseURLTest
	}

	callbackBase := strings.TrimSpace(cfgMgr.GetConfigString(common.EnvAPIURL))
	if callbackBase == "" {
		callbackBase = strings.TrimSpace(cfgMgr.GetConfigString("APP_URL"))
	}
	redirectURI := ""
	if callbackBase != "" {
		redirectURI = strings.TrimRight(callbackBase, "/") + CallbackPath
	}

	return Config{
		Env:               env,
		ClientID:          clientID,
		ClientSecret:      clientSecret,
		APIGWClientID:     apigwClientID,
		APIGWClientSecret: apigwClientSecret,
		OAuthBaseURL:      oauthBase,
		APIBaseURL:        apiBase,
		RedirectURI:       redirectURI,
	}
}

// IsConfigured reports whether both OAuth2 and API Gateway (APIgw) credential pairs are present.
func (c Config) IsConfigured() bool {
	return c.ClientID != "" && c.ClientSecret != "" && c.APIGWClientID != "" && c.APIGWClientSecret != ""
}
