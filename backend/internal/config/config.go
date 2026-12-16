// Package config loads process configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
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
	// Google enables Google Calendar. Optional: on when BELKA_GOOGLE_CLIENT_ID is set.
	Google *Google
	// WebURL is the board's public HTTPS address, e.g. https://belka.example.com/app/.
	// Optional: when set, the bot's menu button opens the board as a Mini App.
	WebURL string
	// WebDir holds the board's built app, served at /app/. Optional: the image sets it.
	WebDir string
}

// Google is the Google Calendar configuration.
type Google struct {
	// PublicURL is the HTTPS origin Google redirects back to, e.g. https://belka.example.com.
	PublicURL    string
	ClientID     string
	ClientSecret string
	// TokenKey is the base64 AES-256 key that encrypts users' refresh tokens.
	TokenKey string
}

// Load reads the configuration from the environment and fails fast on missing required values.
func Load() (Config, error) {
	cfg := Config{
		DatabaseURL:   os.Getenv("BELKA_DATABASE_URL"),
		TelegramToken: os.Getenv("BELKA_TELEGRAM_TOKEN"),
		HTTPAddr:      os.Getenv("BELKA_HTTP_ADDR"),
		OpenAIAPIKey:  os.Getenv("BELKA_OPENAI_API_KEY"),
		WebURL:        os.Getenv("BELKA_WEB_URL"),
		WebDir:        os.Getenv("BELKA_WEB_DIR"),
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
	if cfg.WebURL != "" {
		if u, err := url.Parse(cfg.WebURL); err != nil || u.Scheme != "https" || u.Host == "" {
			return Config{}, fmt.Errorf("BELKA_WEB_URL %q must be an https URL: Telegram opens Mini Apps only over HTTPS", cfg.WebURL)
		}
	}
	google, err := loadGoogle()
	if err != nil {
		return Config{}, err
	}
	cfg.Google = google
	return cfg, nil
}

// loadGoogle returns nil if Google Calendar is off; once the client ID is set, the rest is required.
func loadGoogle() (*Google, error) {
	g := Google{
		PublicURL:    strings.TrimSuffix(os.Getenv("BELKA_PUBLIC_URL"), "/"),
		ClientID:     os.Getenv("BELKA_GOOGLE_CLIENT_ID"),
		ClientSecret: os.Getenv("BELKA_GOOGLE_CLIENT_SECRET"),
		TokenKey:     os.Getenv("BELKA_TOKEN_KEY"),
	}
	if g.ClientID == "" {
		return nil, nil
	}
	for name, value := range map[string]string{
		"BELKA_PUBLIC_URL":           g.PublicURL,
		"BELKA_GOOGLE_CLIENT_SECRET": g.ClientSecret,
		"BELKA_TOKEN_KEY":            g.TokenKey,
	} {
		if value == "" {
			return nil, fmt.Errorf("%s is required when BELKA_GOOGLE_CLIENT_ID is set", name)
		}
	}
	if err := checkPublicURL(g.PublicURL); err != nil {
		return nil, fmt.Errorf("BELKA_PUBLIC_URL %q: %w", g.PublicURL, err)
	}
	return &g, nil
}

// checkPublicURL accepts a bare HTTPS origin, such as https://belka.example.com:
// the OAuth callback path is appended to it.
func checkPublicURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	switch {
	case u.Scheme != "https":
		return errors.New("must be https: Google redirects only to HTTPS")
	case u.Hostname() == "":
		return errors.New("has no host")
	case u.User != nil, u.Path != "", u.RawQuery != "", u.Fragment != "", u.ForceQuery:
		return errors.New("must be just scheme and host, like https://belka.example.com")
	}
	return nil
}
