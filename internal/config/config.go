package config

import (
	"fmt"
	"os"
	"time"

	"github.com/joho/godotenv"
)

// Config holds application configuration loaded from environment variables.
type Config struct {
	AppEnv            string
	AppPort           string
	MockPrincipalPort string
	DatabaseURL       string
	MockDatabaseURL   string
	PrincipalBaseURL  string
	PrincipalTimeout  time.Duration
	CallbackSecret    string
	CallbackTargetURL string
	LogLevel          string
}

// Load reads configuration from environment variables (and optional .env file)
// and validates required fields.
func Load() (*Config, error) {
	// Load .env if present; ignore error when running in container or CI without .env.
	_ = godotenv.Load()

	cfg := &Config{
		AppEnv:            getEnvOrDefault("APP_ENV", "development"),
		AppPort:           getEnvOrDefault("APP_PORT", "8080"),
		MockPrincipalPort: getEnvOrDefault("MOCK_PRINCIPAL_PORT", "8081"),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		MockDatabaseURL:   os.Getenv("MOCK_DATABASE_URL"),
		PrincipalBaseURL:  getEnvOrDefault("PRINCIPAL_BASE_URL", "http://localhost:8081"),
		CallbackSecret:    os.Getenv("CALLBACK_SECRET"),
		CallbackTargetURL: getEnvOrDefault("CALLBACK_TARGET_URL", "http://localhost:8080/callbacks/principal"),
		LogLevel:          getEnvOrDefault("LOG_LEVEL", "info"),
	}

	timeoutStr := getEnvOrDefault("PRINCIPAL_TIMEOUT", "2s")
	timeout, err := time.ParseDuration(timeoutStr)
	if err != nil {
		return nil, fmt.Errorf("invalid PRINCIPAL_TIMEOUT %q: %w", timeoutStr, err)
	}
	cfg.PrincipalTimeout = timeout

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.MockDatabaseURL == "" {
		cfg.MockDatabaseURL = cfg.DatabaseURL
	}
	if cfg.CallbackSecret == "" {
		return nil, fmt.Errorf("CALLBACK_SECRET is required")
	}

	return cfg, nil
}

func getEnvOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
