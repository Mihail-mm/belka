package config

import "testing"

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("BELKA_DATABASE_URL", "")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when BELKA_DATABASE_URL is empty")
	}
}

func TestLoadDefaultsHTTPAddr(t *testing.T) {
	t.Setenv("BELKA_DATABASE_URL", "postgres://localhost/belka")
	t.Setenv("BELKA_HTTP_ADDR", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q, want %q", cfg.HTTPAddr, ":8080")
	}
}
