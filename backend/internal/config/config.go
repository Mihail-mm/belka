// Package config loads process configuration from environment variables.
package config

import (
	"errors"
	"os"
)

// Config is the process configuration.
type Config struct {
	// DatabaseURL is a PostgreSQL connection string. Required.
	DatabaseURL string
	// TelegramToken is the bot token from @BotFather. Required.
	TelegramToken string
	// HTTPAddr is the listen address for the ops HTTP server (/healthz, /readyz).
	HTTPAddr string
	// OpenAIAPIKey enables voice capture: voice messages are transcribed with OpenAI. Optional.
	OpenAIAPIKey string
}

// Load reads the configuration from the environment and fails fast on missing required values.
func Load() (Config, error) {
	cfg := Config{
		DatabaseURL:   os.Getenv("BELKA_DATABASE_URL"),
		TelegramToken: os.Getenv("BELKA_TELEGRAM_TOKEN"),
		HTTPAddr:      os.Getenv("BELKA_HTTP_ADDR"),
		OpenAIAPIKey:  os.Getenv("BELKA_OPENAI_API_KEY"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("BELKA_DATABASE_URL is required")
	}
	if cfg.TelegramToken == "" {
		return Config{}, errors.New("BELKA_TELEGRAM_TOKEN is required")
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = ":8080"
	}
	return cfg, nil
}
