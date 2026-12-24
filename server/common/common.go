package common

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/tingdahl/goutils/config"
)

// Forward Config() and Env constants from goutils/config for backward compatibility.
func Config() *config.ConfigManager {
	return config.Config()
}

const (
	EnvEnvironment         = config.EnvEnvironment
	EnvPort                = config.EnvPort
	EnvDefaultTimezone     = config.EnvDefaultTimezone
	EnvAssetsURL           = config.EnvAssetsURL
	EnvAssetsBaseURL       = config.EnvAssetsBaseURL
	EnvCORSAllowedOrigins  = config.EnvCORSAllowedOrigins
	EnvAllowedOrigin       = config.EnvAllowedOrigin
	EnvS3Region            = config.EnvS3Region
	EnvS3AppDataName       = config.EnvS3AppDataName
	EnvS3Endpoint          = config.EnvS3Endpoint
	EnvPublicCloud         = config.EnvPublicCloud
	EnvOIDCProvidersConfig = config.EnvOIDCProvidersConfig
	EnvHealthCheckAPIKey   = config.EnvHealthCheckAPIKey
	EnvCronSecret          = config.EnvCronSecret
	EnvAppDomain           = config.EnvAppDomain
	EnvAPIBaseURL          = config.EnvAPIBaseURL
	EnvTrustedProxies      = config.EnvTrustedProxies

	EnvAppURL              = "APP_URL"
	EnvAPIURL              = "API_URL"
	EnvIncomingEmailDomain = "INCOMING_EMAIL_DOMAIN"
	EnvS3Bucket            = "S3_BUCKET"
	EnvAWSAccessKeyID      = "AWS_ACCESS_KEY_ID"
	EnvAWSSecretAccessKey  = "AWS_SECRET_ACCESS_KEY"
	EnvGCSBucket           = "GCS_BUCKET"
	EnvGoogleCloudProject  = "GOOGLE_CLOUD_PROJECT"
)

const (
	HealthStatusOK  = "ok"
	HealthStatusNOK = "nok"

	// SiteAdminCompanyID is the special company ID representing root/global site admin privileges across all companies.
	SiteAdminCompanyID int64 = 1

	// CompaniesPathPrefix is the top-level object storage directory prefix for all company data.
	CompaniesPathPrefix = "companies"

	// IncomingAttachmentsPathPrefix is the top-level object storage directory prefix for incoming email attachments.
	IncomingAttachmentsPathPrefix = "incoming_attachments"
)

// CompanyPathPrefix returns the storage prefix for a given company ID (e.g. "companies/123").
func CompanyPathPrefix(companyId string) string {
	return fmt.Sprintf("%s/%s", CompaniesPathPrefix, companyId)
}

// IncomingAttachmentsPrefix returns the storage prefix for incoming email attachments of a company.
func IncomingAttachmentsPrefix(companyId string) string {
	return fmt.Sprintf("%s/%s/", IncomingAttachmentsPathPrefix, companyId)
}

var (
	Environment     string
	DefaultLocation *time.Location
)

func init() {
	loc, err := time.LoadLocation("Europe/Stockholm")
	if err == nil {
		DefaultLocation = loc
	} else {
		DefaultLocation = time.UTC
	}
}

func Init() error {
	Environment = Config().GetEnvironment()

	if err := Config().ValidateEnvironment(); err != nil {
		slog.Error(err.Error())
		return err
	}

	tzName := Config().GetDefaultTimezone()
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return fmt.Errorf("invalid DEFAULT_TIMEZONE %q: %w", tzName, err)
	}
	DefaultLocation = loc

	return nil
}

func GetDateNumber(year int32, month int32, day int32) int32 {
	return year*10000 + month*100 + day
}

func GetDateNumberFromTime(date time.Time) int32 {
	return GetDateNumber(int32(date.Year()), int32(date.Month()), int32(date.Day()))
}

// TimeFromDateNumber parses YYYYMMDD into time.Time at midnight.
func TimeFromDateNumber(dateNumber int32) time.Time {
	year := int(dateNumber / 10000)
	month := time.Month((dateNumber % 10000) / 100)
	day := int(dateNumber % 100)
	return time.Date(year, month, day, 0, 0, 0, 0, DefaultLocation)
}

// AddDaysToDateNumber adds the specified number of days to a YYYYMMDD date integer.
func AddDaysToDateNumber(dateNumber int32, days int) int32 {
	t := TimeFromDateNumber(dateNumber)
	t = t.AddDate(0, 0, days)
	return GetDateNumberFromTime(t)
}
