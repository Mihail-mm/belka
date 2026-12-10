package config

import "testing"

func clearVoiceConfig(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"BELKA_OPENAI_API_KEY", "BELKA_R2_ACCOUNT_ID", "BELKA_R2_ACCESS_KEY_ID",
		"BELKA_R2_SECRET_ACCESS_KEY", "BELKA_R2_VOICE_BUCKET",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	clearVoiceConfig(t)
	t.Setenv("BELKA_DATABASE_URL", "")
	t.Setenv("BELKA_TELEGRAM_TOKEN", "token")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when BELKA_DATABASE_URL is empty")
	}
}

func TestLoadRequiresTelegramToken(t *testing.T) {
	clearVoiceConfig(t)
	t.Setenv("BELKA_DATABASE_URL", "postgres://localhost/belka")
	t.Setenv("BELKA_TELEGRAM_TOKEN", "")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when BELKA_TELEGRAM_TOKEN is empty")
	}
}

func TestLoadDefaultsHTTPAddr(t *testing.T) {
	clearVoiceConfig(t)
	t.Setenv("BELKA_DATABASE_URL", "postgres://localhost/belka")
	t.Setenv("BELKA_TELEGRAM_TOKEN", "token")
	t.Setenv("BELKA_HTTP_ADDR", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q, want %q", cfg.HTTPAddr, ":8080")
	}
}
