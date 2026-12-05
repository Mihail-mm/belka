package telegram

import "testing"

func TestIsStartCommand(t *testing.T) {
	usernames := []string{"belka_bot", "belka_alias_bot"}
	tests := []struct {
		text string
		want bool
	}{
		{"/start", true},
		{"/start payload", true},
		{"/start@belka_bot", true},
		{"/start@belka_bot payload", true},
		{"/start@Belka_Bot", true},
		{"/start@belka_alias_bot", true},
		{"/start@other_bot", false},
		{"/start@", false},
		{"/starting", false},
		{"/inbox", false},
		{"start", false},
	}
	for _, tt := range tests {
		if got := isStartCommand(tt.text, usernames); got != tt.want {
			t.Errorf("isStartCommand(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}
