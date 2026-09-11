package common

import (
	"testing"
)

func TestConfigManager_Defaults(t *testing.T) {
	// Empty lookup returns empty string for everything
	cfg := NewConfigManager(func(key string) string { return "" })

	if env := cfg.GetEnvironment(); env != DefaultEnvironment {
		t.Errorf("Expected default environment %q, got %q", DefaultEnvironment, env)
	}

	if err := cfg.ValidateEnvironment(); err != nil {
		t.Errorf("Default environment should be valid, got err: %v", err)
	}

	if port := cfg.GetPort(); port != DefaultPort {
		t.Errorf("Expected default port %q, got %q", DefaultPort, port)
	}

	if tz := cfg.GetDefaultTimezone(); tz != DefaultTimezone {
		t.Errorf("Expected default timezone %q, got %q", DefaultTimezone, tz)
	}

	if assets := cfg.GetAssetsURL(); assets != "" {
		t.Errorf("Expected empty assets URL, got %q", assets)
	}

	if cors := cfg.GetCORSAllowedOrigins(); cors != "" {
		t.Errorf("Expected empty CORS allowed origins, got %q", cors)
	}

	if scwProj := cfg.GetSCWProjectID(); scwProj != "" {
		t.Errorf("Expected empty SCW project ID, got %q", scwProj)
	}

	if s3Reg := cfg.GetS3Region(); s3Reg != "" {
		t.Errorf("Expected empty S3 region, got %q", s3Reg)
	}
}

func TestConfigManager_EnvironmentValidation(t *testing.T) {
	validEnvs := []string{"dev", "stage", "prod"}
	for _, env := range validEnvs {
		cfg := NewConfigManager(func(k string) string {
			if k == EnvEnvironment {
				return env
			}
			return ""
		})
		if err := cfg.ValidateEnvironment(); err != nil {
			t.Errorf("Expected environment %q to be valid, got: %v", env, err)
		}
	}

	invalidCfg := NewConfigManager(func(k string) string {
		if k == EnvEnvironment {
			return "production"
		}
		return ""
	})
	if err := invalidCfg.ValidateEnvironment(); err == nil {
		t.Error("Expected validation error for 'production', got nil")
	}
}

func TestConfigManager_Fallbacks(t *testing.T) {
	// 1. Assets URL fallback to ASSETS_BASE_URL
	cfgAssets := NewConfigManager(func(k string) string {
		if k == EnvAssetsBaseURL {
			return "https://cdn.example.com"
		}
		return ""
	})
	if got := cfgAssets.GetAssetsURL(); got != "https://cdn.example.com" {
		t.Errorf("Expected fallback to ASSETS_BASE_URL, got %q", got)
	}

	// 1b. Assets URL primary takes precedence
	cfgAssetsPrimary := NewConfigManager(func(k string) string {
		if k == EnvAssetsURL {
			return "https://assets.example.com"
		}
		if k == EnvAssetsBaseURL {
			return "https://cdn.example.com"
		}
		return ""
	})
	if got := cfgAssetsPrimary.GetAssetsURL(); got != "https://assets.example.com" {
		t.Errorf("Expected ASSETS_URL precedence, got %q", got)
	}

	// 2. CORS fallback to ALLOWED_ORIGIN
	cfgCORS := NewConfigManager(func(k string) string {
		if k == EnvAllowedOrigin {
			return "https://app.example.com"
		}
		return ""
	})
	if got := cfgCORS.GetCORSAllowedOrigins(); got != "https://app.example.com" {
		t.Errorf("Expected fallback to ALLOWED_ORIGIN, got %q", got)
	}

	// 3. SCW project ID fallback to SCW_DEFAULT_PROJECT_ID
	cfgSCWProj := NewConfigManager(func(k string) string {
		if k == EnvSCWDefaultProjectID {
			return "default-scw-project-123"
		}
		return ""
	})
	if got := cfgSCWProj.GetSCWProjectID(); got != "default-scw-project-123" {
		t.Errorf("Expected fallback to SCW_DEFAULT_PROJECT_ID, got %q", got)
	}

	// 4. S3 region fallbacks: S3_REGION -> SCW_REGION -> SCW_DEFAULT_ZONE
	cfgS3Region1 := NewConfigManager(func(k string) string {
		if k == EnvSCWRegion {
			return "fr-par"
		}
		if k == EnvSCWDefaultZone {
			return "nl-ams"
		}
		return ""
	})
	if got := cfgS3Region1.GetS3Region(); got != "fr-par" {
		t.Errorf("Expected fallback to SCW_REGION, got %q", got)
	}

	cfgS3Region2 := NewConfigManager(func(k string) string {
		if k == EnvSCWDefaultZone {
			return "nl-ams"
		}
		return ""
	})
	if got := cfgS3Region2.GetS3Region(); got != "nl-ams" {
		t.Errorf("Expected fallback to SCW_DEFAULT_ZONE, got %q", got)
	}

	cfgS3Region3 := NewConfigManager(func(k string) string {
		if k == EnvS3Region {
			return "pl-waw"
		}
		if k == EnvSCWRegion {
			return "fr-par"
		}
		return ""
	})
	if got := cfgS3Region3.GetS3Region(); got != "pl-waw" {
		t.Errorf("Expected S3_REGION precedence, got %q", got)
	}
}

func TestConfigManager_GetSecret(t *testing.T) {
	cfg := NewConfigManager(func(k string) string {
		if k == "CUSTOM_SECRET" {
			return "super-secret-value"
		}
		return ""
	})

	if val := cfg.GetSecret("CUSTOM_SECRET"); val != "super-secret-value" {
		t.Errorf("Expected 'super-secret-value', got %q", val)
	}

	if val := cfg.GetSecret("NON_EXISTENT"); val != "" {
		t.Errorf("Expected empty string for non-existent secret, got %q", val)
	}
}
