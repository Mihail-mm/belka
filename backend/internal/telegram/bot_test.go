package telegram

import "testing"

func TestIsStartCommand(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"/start", true},
		{"/start payload", true},
		{"/start@belka_bot", true},
		{"/start@belka_bot payload", true},
		{"/starting", false},
		{"/inbox", false},
		{"start", false},
	}
	for _, tt := range tests {
		if got := isStartCommand(tt.text); got != tt.want {
			t.Errorf("isStartCommand(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}
