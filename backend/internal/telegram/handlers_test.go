package telegram

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// fakeIdentity keeps users in memory, keyed by Telegram ID.
type fakeIdentity struct {
	users map[int64]identity.User
}

func newFakeIdentity() *fakeIdentity { return &fakeIdentity{users: map[int64]identity.User{}} }

func (f *fakeIdentity) FindByTelegramID(_ context.Context, telegramID int64) (identity.User, error) {
	u, ok := f.users[telegramID]
	if !ok {
		return identity.User{}, identity.ErrNotFound
	}
	return u, nil
}

func (f *fakeIdentity) RegisterTelegram(_ context.Context, telegramID int64, locale i18n.Locale) (identity.User, error) {
	if _, ok := f.users[telegramID]; ok {
		return identity.User{}, identity.ErrAlreadyRegistered
	}
	u := identity.User{ID: uuid.New(), Locale: locale}
	f.users[telegramID] = u
	return u, nil
}

// fakeCapture records captured texts.
type fakeCapture struct {
	captured []string
}

func (f *fakeCapture) CaptureText(_ context.Context, _ uuid.UUID, content string) (uuid.UUID, error) {
	f.captured = append(f.captured, content)
	return uuid.New(), nil
}

const tgUser int64 = 42

func TestStartAsksNewUserForLanguage(t *testing.T) {
	h := NewHandlers(newFakeIdentity(), &fakeCapture{})

	reply, err := h.Start(t.Context(), tgUser)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Text != i18n.ChooseLanguage {
		t.Fatalf("text = %q, want language choice", reply.Text)
	}
	if len(reply.Keyboard) != 1 || len(reply.Keyboard[0]) != len(i18n.Locales) {
		t.Fatalf("keyboard = %+v, want one button per locale", reply.Keyboard)
	}
	for _, btn := range reply.Keyboard[0] {
		if len(btn.Data) > 64 {
			t.Errorf("callback data %q exceeds Telegram's 64-byte limit", btn.Data)
		}
	}
}

func TestChooseLanguageRegistersUser(t *testing.T) {
	ids := newFakeIdentity()
	h := NewHandlers(ids, &fakeCapture{})

	reply, err := h.ChooseLanguage(t.Context(), tgUser, "lang:ru")
	if err != nil {
		t.Fatal(err)
	}
	if got := ids.users[tgUser].Locale; got != i18n.RU {
		t.Fatalf("registered locale = %q, want ru", got)
	}
	if reply.Text != i18n.T(i18n.RU, i18n.Welcome) {
		t.Fatalf("text = %q, want welcome in ru", reply.Text)
	}
}

// A second tap on a language button must greet, not fail.
func TestChooseLanguageTwiceGreets(t *testing.T) {
	h := NewHandlers(newFakeIdentity(), &fakeCapture{})
	if _, err := h.ChooseLanguage(t.Context(), tgUser, "lang:en"); err != nil {
		t.Fatal(err)
	}

	reply, err := h.ChooseLanguage(t.Context(), tgUser, "lang:ru")
	if err != nil {
		t.Fatal(err)
	}
	if reply.Text != i18n.T(i18n.EN, i18n.Welcome) {
		t.Fatalf("text = %q, want welcome in the originally chosen locale", reply.Text)
	}
}

func TestChooseLanguageRejectsUnknownLocale(t *testing.T) {
	h := NewHandlers(newFakeIdentity(), &fakeCapture{})
	if _, err := h.ChooseLanguage(t.Context(), tgUser, "lang:de"); err == nil {
		t.Fatal("expected an error for an unsupported locale")
	}
}

func TestTextIsCapturedForRegisteredUser(t *testing.T) {
	capture := &fakeCapture{}
	h := NewHandlers(newFakeIdentity(), capture)
	if _, err := h.ChooseLanguage(t.Context(), tgUser, "lang:en"); err != nil {
		t.Fatal(err)
	}

	reply, err := h.Text(t.Context(), tgUser, "buy milk")
	if err != nil {
		t.Fatal(err)
	}
	if len(capture.captured) != 1 || capture.captured[0] != "buy milk" {
		t.Fatalf("captured = %v, want [buy milk]", capture.captured)
	}
	if reply.Text != i18n.T(i18n.EN, i18n.Captured) {
		t.Fatalf("text = %q, want captured confirmation", reply.Text)
	}
}

func TestTextFromUnregisteredUserIsNotCaptured(t *testing.T) {
	capture := &fakeCapture{}
	h := NewHandlers(newFakeIdentity(), capture)

	reply, err := h.Text(t.Context(), tgUser, "buy milk")
	if err != nil {
		t.Fatal(err)
	}
	if len(capture.captured) != 0 {
		t.Fatalf("captured = %v, want nothing", capture.captured)
	}
	if reply.Text != i18n.StartFirst {
		t.Fatalf("text = %q, want start-first hint", reply.Text)
	}
}

func TestUnknownCommandIsNotCaptured(t *testing.T) {
	capture := &fakeCapture{}
	h := NewHandlers(newFakeIdentity(), capture)
	if _, err := h.ChooseLanguage(t.Context(), tgUser, "lang:en"); err != nil {
		t.Fatal(err)
	}

	reply, err := h.Text(t.Context(), tgUser, "/inbox")
	if err != nil {
		t.Fatal(err)
	}
	if len(capture.captured) != 0 {
		t.Fatalf("captured = %v, want nothing", capture.captured)
	}
	if reply.Text != i18n.T(i18n.EN, i18n.UnknownCommand) {
		t.Fatalf("text = %q, want unknown command", reply.Text)
	}
}
