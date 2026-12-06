package telegram

import "testing"

func TestCommand(t *testing.T) {
	usernames := []string{"belka_bot", "belka_alias_bot"}
	tests := []struct {
		text string
		want string
	}{
		{"/start", "/start"},
		{"/start payload", "/start"},
		{"/start@belka_bot", "/start"},
		{"/start@belka_bot payload", "/start"},
		{"/start@Belka_Bot", "/start"},
		{"/start@belka_alias_bot", "/start"},
		{"/inbox", "/inbox"},
		{"/cancel@belka_bot", "/cancel"},
		{"/start@other_bot", ""},
		{"/start@", ""},
		{"start", ""},
		{"buy milk", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := command(tt.text, usernames); got != tt.want {
			t.Errorf("command(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
}
