package common

import (
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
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
)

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

// GetGitCommit returns the git commit checksum embedded in the binary at build time.
func GetGitCommit() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				return setting.Value
			}
		}
	}
	return ""
}
