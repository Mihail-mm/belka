package telegram

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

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

// go-telegram/bot runs handlers in goroutines without recover: a panic in one
// update must be logged, not crash the bot for every user.
func TestDispatchRecoversFromPanic(t *testing.T) {
	var logs strings.Builder
	b := &Bot{logger: slog.New(slog.NewTextHandler(&logs, nil))} // nil handlers: any update panics
	b.dispatch(t.Context(), nil, &models.Update{ID: 7, Message: &models.Message{
		Chat: models.Chat{Type: models.ChatTypePrivate},
		From: &models.User{ID: 1},
		Text: "/start",
	}})
	if !strings.Contains(logs.String(), "panic") || !strings.Contains(logs.String(), "update_id=7") {
		t.Fatalf("log = %q, want the panic with the update ID", logs.String())
	}
}

func TestInlineKeyboardOpensWebApp(t *testing.T) {
	kb := inlineKeyboard([][]Button{{{Text: "board", WebApp: "https://belka.example/app/"}, {Text: "next", Data: "pg:n:1"}}})
	board, next := kb.InlineKeyboard[0][0], kb.InlineKeyboard[0][1]
	if board.WebApp == nil || board.WebApp.URL != "https://belka.example/app/" || board.CallbackData != "" {
		t.Fatalf("board button = %+v", board)
	}
	if next.WebApp != nil || next.CallbackData != "pg:n:1" {
		t.Fatalf("callback button = %+v", next)
	}
}
