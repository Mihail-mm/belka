package telegram

import (
	"testing"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

func TestVoiceIsCaptured(t *testing.T) {
	x := newHarness(t)
	u := x.registered()

	r := x.must(x.h.Voice(t.Context(), tgUser, "file-1", 12_000, 42))

	wantText(t, last(r), en(i18n.VoiceProcessing))
	if len(x.gtd.voices) != 1 {
		t.Fatalf("captured %d voice messages, want 1", len(x.gtd.voices))
	}
	if v := x.gtd.voices[0]; v.userID != u.ID || v.fileID != "file-1" || v.messageID != 42 {
		t.Fatalf("captured %+v, want file-1 of message 42 for the user", v)
	}
}

func TestVoiceTooLarge(t *testing.T) {
	x := newHarness(t)
	x.registered()
	wantText(t, last(x.must(x.h.Voice(t.Context(), tgUser, "big", maxVoiceBytes+1, 42))), en(i18n.VoiceTooLarge))
	if len(x.gtd.voices) != 0 {
		t.Fatal("a too large voice message was captured")
	}
}

func TestVoiceNeedsRegistration(t *testing.T) {
	x := newHarness(t)
	wantText(t, last(x.must(x.h.Voice(t.Context(), tgUser, "file-1", 12_000, 42))), i18n.StartFirst)
	if len(x.gtd.voices) != 0 {
		t.Fatal("captured a voice message of an unregistered user")
	}
}

// Without an OpenAI key voice messages are not captured, and other messages say what the bot understands.
func TestVoiceOff(t *testing.T) {
	x := newHarness(t)
	x.registered()
	x.h.voice = false
	wantText(t, last(x.must(x.h.Voice(t.Context(), tgUser, "file-1", 12_000, 42))), en(i18n.OnlyText))
	if len(x.gtd.voices) != 0 {
		t.Fatal("captured a voice message with voice capture off")
	}
	wantText(t, last(x.must(x.h.Unsupported(t.Context(), tgUser))), en(i18n.OnlyText))

	x.h.voice = true
	wantText(t, last(x.must(x.h.Unsupported(t.Context(), tgUser))), en(i18n.TextAndVoice))
}
