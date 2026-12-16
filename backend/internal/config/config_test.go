package config

import "testing"

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("BELKA_DATABASE_URL", "")
	t.Setenv("BELKA_TELEGRAM_TOKEN", "token")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when BELKA_DATABASE_URL is empty")
	}
}

func TestLoadRequiresTelegramToken(t *testing.T) {
	t.Setenv("BELKA_DATABASE_URL", "postgres://localhost/belka")
	t.Setenv("BELKA_TELEGRAM_TOKEN", "")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when BELKA_TELEGRAM_TOKEN is empty")
	}
}

func TestLoadDefaultsHTTPAddr(t *testing.T) {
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

func TestLoadGoogle(t *testing.T) {
	full := map[string]string{
		"BELKA_PUBLIC_URL":           "https://belka.example.com/",
		"BELKA_GOOGLE_CLIENT_ID":     "id",
		"BELKA_GOOGLE_CLIENT_SECRET": "secret",
		"BELKA_TOKEN_KEY":            "key",
	}
	tests := []struct {
		name    string
		change  map[string]string
		wantOn  bool
		wantErr bool
	}{
		{name: "all set", wantOn: true},
		{name: "off without client ID", change: map[string]string{"BELKA_GOOGLE_CLIENT_ID": "", "BELKA_TOKEN_KEY": ""}},
		{name: "missing secret", change: map[string]string{"BELKA_GOOGLE_CLIENT_SECRET": ""}, wantErr: true},
		{name: "missing token key", change: map[string]string{"BELKA_TOKEN_KEY": ""}, wantErr: true},
		{name: "missing public URL", change: map[string]string{"BELKA_PUBLIC_URL": ""}, wantErr: true},
		{name: "plain HTTP", change: map[string]string{"BELKA_PUBLIC_URL": "http://belka.example.com"}, wantErr: true},
		{name: "query", change: map[string]string{"BELKA_PUBLIC_URL": "https://belka.example.com?foo=bar"}, wantErr: true},
		{name: "fragment", change: map[string]string{"BELKA_PUBLIC_URL": "https://belka.example.com#top"}, wantErr: true},
		{name: "path", change: map[string]string{"BELKA_PUBLIC_URL": "https://belka.example.com/belka"}, wantErr: true},
		{name: "no host", change: map[string]string{"BELKA_PUBLIC_URL": "https://"}, wantErr: true},
		{name: "user info", change: map[string]string{"BELKA_PUBLIC_URL": "https://me@belka.example.com"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("BELKA_DATABASE_URL", "postgres://localhost/belka")
			t.Setenv("BELKA_TELEGRAM_TOKEN", "token")
			for k, v := range full {
				t.Setenv(k, v)
			}
			for k, v := range tt.change {
				t.Setenv(k, v)
			}

			cfg, err := Load()
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if (cfg.Google != nil) != tt.wantOn {
				t.Fatalf("Google = %+v, want on = %v", cfg.Google, tt.wantOn)
			}
			if tt.wantOn && cfg.Google.PublicURL != "https://belka.example.com" {
				t.Fatalf("PublicURL = %q, want the trailing slash trimmed", cfg.Google.PublicURL)
			}
		})
	}
}

func TestLoadWebURL(t *testing.T) {
	t.Setenv("BELKA_DATABASE_URL", "postgres://localhost/belka")
	t.Setenv("BELKA_TELEGRAM_TOKEN", "token")

	t.Setenv("BELKA_WEB_URL", "https://belka.example.com/app/")
	if cfg, err := Load(); err != nil || cfg.WebURL != "https://belka.example.com/app/" {
		t.Fatalf("Load = %+v, %v", cfg, err)
	}
	t.Setenv("BELKA_WEB_URL", "http://belka.example.com/app/")
	if _, err := Load(); err == nil {
		t.Fatal("a Mini App URL without HTTPS was accepted")
	}
}
