package common

import (
	"fmt"
	"log/slog"
	"os"
	"time"
)

const (
	envEnvironment     = "ENVIRONMENT"
	envDev             = "dev"
	envProd            = "prod"
	envStage           = "stage"
	envDefaultTimezone = "DEFAULT_TIMEZONE"

	HealthStatusOK  = "OK"
	HealthStatusNOK = "NOK"

	// SiteAdminCompanyID is the special company ID representing root/global site admin privileges across all companies.
	SiteAdminCompanyID int64 = 1

	// CompaniesPathPrefix is the top-level object storage directory prefix for all company data.
	CompaniesPathPrefix = "companies"
)

// CompanyPathPrefix returns the storage prefix for a given company ID (e.g. "companies/123").
func CompanyPathPrefix(companyId string) string {
	return fmt.Sprintf("%s/%s", CompaniesPathPrefix, companyId)
}

var (
	Environment     string
	DefaultLocation *time.Location
)

func Init() error {
	Environment = os.Getenv(envEnvironment)

	if Environment == "" {
		Environment = envDev
		slog.Warn("ENVIRONMENT not set, defaulting to dev")
	}

	if Environment != envDev && Environment != envProd && Environment != envStage {
		var errMsg = fmt.Sprintf("Invalid ENVIRONMENT specified: %s", Environment)
		slog.Error(errMsg)
		return fmt.Errorf("%s", errMsg)
	}

	tzName := os.Getenv(envDefaultTimezone)
	if tzName == "" {
		tzName = "Europe/Stockholm"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		slog.Warn("Failed to load timezone, fallback to UTC", "tz", tzName, "error", err)
		DefaultLocation = time.UTC
	} else {
		DefaultLocation = loc
	}

	return nil
}

func IsDev() bool {
	return Environment == envDev
}

func IsProd() bool {
	return Environment == envProd
}

func IsStage() bool {
	return Environment == envStage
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
	loc := DefaultLocation
	if loc == nil {
		loc = time.UTC
	}
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

// AddDaysToDateNumber adds the specified number of days to a YYYYMMDD date integer.
func AddDaysToDateNumber(dateNumber int32, days int) int32 {
	t := TimeFromDateNumber(dateNumber)
	t = t.AddDate(0, 0, days)
	return GetDateNumberFromTime(t)
}
