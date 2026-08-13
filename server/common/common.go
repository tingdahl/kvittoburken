package common

import (
	"fmt"
	"log/slog"
	"os"
)

const (
	envEnvironment = "ENVIRONMENT"
	envDev         = "dev"
	envProd        = "prod"
	envStage       = "stage"
)

var Environment string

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
