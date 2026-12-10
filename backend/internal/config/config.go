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
	// Voice transcription is enabled when the OpenAI key and all R2 settings are present.
	OpenAIAPIKey  string
	R2AccountID   string
	R2AccessKeyID string
	R2SecretKey   string
	R2VoiceBucket string
	VoiceEnabled  bool
}

// Load reads the configuration from the environment and fails fast on missing required values.
func Load() (Config, error) {
	cfg := Config{
		DatabaseURL:   os.Getenv("BELKA_DATABASE_URL"),
		TelegramToken: os.Getenv("BELKA_TELEGRAM_TOKEN"),
		HTTPAddr:      os.Getenv("BELKA_HTTP_ADDR"),
		OpenAIAPIKey:  os.Getenv("BELKA_OPENAI_API_KEY"),
		R2AccountID:   os.Getenv("BELKA_R2_ACCOUNT_ID"),
		R2AccessKeyID: os.Getenv("BELKA_R2_ACCESS_KEY_ID"),
		R2SecretKey:   os.Getenv("BELKA_R2_SECRET_ACCESS_KEY"),
		R2VoiceBucket: os.Getenv("BELKA_R2_VOICE_BUCKET"),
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
	voiceValues := []string{cfg.OpenAIAPIKey, cfg.R2AccountID, cfg.R2AccessKeyID, cfg.R2SecretKey, cfg.R2VoiceBucket}
	filled := 0
	for _, value := range voiceValues {
		if value != "" {
			filled++
		}
	}
	if filled != 0 && filled != len(voiceValues) {
		return Config{}, errors.New("voice input requires BELKA_OPENAI_API_KEY and all BELKA_R2_* settings")
	}
	cfg.VoiceEnabled = filled == len(voiceValues)
	return cfg, nil
}
