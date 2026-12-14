package google

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

type fakeAPI struct {
	exchangeErr error
	revoked     []string
	calendarTZ  string
}

func (f *fakeAPI) AuthURL(state string) string { return "https://accounts.example/auth?state=" + state }

func (f *fakeAPI) Exchange(_ context.Context, code string) (string, error) {
	if f.exchangeErr != nil {
		return "", f.exchangeErr
	}
	return "refresh-" + code, nil
}

func (f *fakeAPI) CreateCalendar(_ context.Context, _, timezone string) (string, error) {
	f.calendarTZ = timezone
	return "belka-calendar", nil
}

func (f *fakeAPI) Revoke(_ context.Context, refreshToken string) error {
	f.revoked = append(f.revoked, refreshToken)
	return nil
}

type account struct {
	sealed     []byte
	calendarID string
}

type fakeStore struct {
	owners   map[uuid.UUID]Owner
	states   map[string]uuid.UUID
	expiry   map[string]time.Time
	accounts map[uuid.UUID]account
}

func newFakeStore(owners ...Owner) *fakeStore {
	s := &fakeStore{
		owners:   map[uuid.UUID]Owner{},
		states:   map[string]uuid.UUID{},
		expiry:   map[string]time.Time{},
		accounts: map[uuid.UUID]account{},
	}
	for _, o := range owners {
		s.owners[o.UserID] = o
	}
	return s
}

func (s *fakeStore) SaveState(_ context.Context, state string, userID uuid.UUID, expiresAt time.Time) error {
	for old, owner := range s.states {
		if owner == userID {
			delete(s.states, old)
		}
	}
	s.states[state], s.expiry[state] = userID, expiresAt
	return nil
}

func (s *fakeStore) DeleteState(_ context.Context, state string) error {
	delete(s.states, state)
	return nil
}

func (s *fakeStore) TakeState(_ context.Context, state string, now time.Time) (Owner, error) {
	userID, ok := s.states[state]
	expiresAt := s.expiry[state]
	delete(s.states, state)
	if !ok || !now.Before(expiresAt) {
		return Owner{}, ErrStateNotFound
	}
	return s.owners[userID], nil
}

func (s *fakeStore) SaveAccount(_ context.Context, userID uuid.UUID, sealed []byte, calendarID string) error {
	s.accounts[userID] = account{sealed: sealed, calendarID: calendarID}
	return nil
}

func (s *fakeStore) SealedToken(_ context.Context, userID uuid.UUID) ([]byte, error) {
	a, ok := s.accounts[userID]
	if !ok {
		return nil, ErrNotConnected
	}
	return a.sealed, nil
}

func (s *fakeStore) Connected(_ context.Context, userID uuid.UUID) (bool, error) {
	_, ok := s.accounts[userID]
	return ok, nil
}

func (s *fakeStore) DeleteAccount(_ context.Context, userID uuid.UUID) error {
	delete(s.accounts, userID)
	return nil
}

func newTestService(t *testing.T, owners ...Owner) (*Service, *fakeAPI, *fakeStore) {
	t.Helper()
	cipher, err := NewCipher(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	api, store := &fakeAPI{}, newFakeStore(owners...)
	s := NewService(api, store, cipher)
	s.now = func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }
	return s, api, store
}

// stateOf pulls the state out of a link made by fakeAPI.AuthURL.
func stateOf(t *testing.T, url string) string {
	t.Helper()
	_, state, ok := strings.Cut(url, "state=")
	if !ok {
		t.Fatalf("no state in %q", url)
	}
	return state
}

func TestConnect(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.RU, Timezone: "Asia/Tbilisi"}
	s, api, store := newTestService(t, owner)
	ctx := t.Context()

	url, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Connect(ctx, stateOf(t, url), "code")
	if err != nil {
		t.Fatal(err)
	}

	if got != owner {
		t.Fatalf("Connect returned %+v, want %+v", got, owner)
	}
	if api.calendarTZ != owner.Timezone {
		t.Fatalf("calendar timezone = %q, want %q", api.calendarTZ, owner.Timezone)
	}
	a := store.accounts[owner.UserID]
	if a.calendarID != "belka-calendar" {
		t.Fatalf("calendar ID = %q", a.calendarID)
	}
	if token, err := s.cipher.Open(a.sealed); err != nil || token != "refresh-code" {
		t.Fatalf("stored token opens to %q, %v; want the refresh token", token, err)
	}
	if strings.Contains(string(a.sealed), "refresh-code") {
		t.Fatal("refresh token is stored in plain text")
	}
}

func TestConnectStateIsSingleUse(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, _, _ := newTestService(t, owner)
	ctx := t.Context()

	url, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(ctx, stateOf(t, url), "code"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(ctx, stateOf(t, url), "code"); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("second Connect err = %v, want ErrStateNotFound", err)
	}
}

func TestConnectExpiredState(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, _, store := newTestService(t, owner)
	ctx := t.Context()

	url, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	start := s.now()
	s.now = func() time.Time { return start.Add(stateTTL) }
	if _, err := s.Connect(ctx, stateOf(t, url), "code"); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("Connect err = %v, want ErrStateNotFound", err)
	}
	if len(store.accounts) != 0 {
		t.Fatal("an expired link connected the account")
	}
}

func TestConnectExchangeFails(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, api, store := newTestService(t, owner)
	api.exchangeErr = ErrScopesMissing
	ctx := t.Context()

	url, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(ctx, stateOf(t, url), "code"); !errors.Is(err, ErrScopesMissing) {
		t.Fatalf("Connect err = %v, want ErrScopesMissing", err)
	}
	if len(store.accounts) != 0 {
		t.Fatal("the account was saved although the exchange failed")
	}
}

func TestDisconnect(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, api, store := newTestService(t, owner)
	ctx := t.Context()
	url, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(ctx, stateOf(t, url), "code"); err != nil {
		t.Fatal(err)
	}

	if manually, err := s.Disconnect(ctx, owner.UserID); err != nil || manually {
		t.Fatalf("Disconnect = %v, %v; want revoked by Belka", manually, err)
	}
	if len(api.revoked) != 1 || api.revoked[0] != "refresh-code" {
		t.Fatalf("revoked = %v, want the refresh token", api.revoked)
	}
	if connected, _ := store.Connected(ctx, owner.UserID); connected {
		t.Fatal("still connected after Disconnect")
	}

	if _, err := s.Disconnect(ctx, owner.UserID); err != nil {
		t.Fatalf("second Disconnect: %v", err)
	}
	if len(api.revoked) != 1 {
		t.Fatal("second Disconnect revoked again")
	}
}

func TestOnlyLatestLinkWorks(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, _, _ := newTestService(t, owner)
	ctx := t.Context()

	first, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(ctx, stateOf(t, first), "code"); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("Connect with the older link err = %v, want ErrStateNotFound", err)
	}
	if _, err := s.Connect(ctx, stateOf(t, second), "code"); err != nil {
		t.Fatal(err)
	}
}

func TestCancelUsesUpTheLink(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, _, _ := newTestService(t, owner)
	ctx := t.Context()

	url, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, stateOf(t, url)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(ctx, stateOf(t, url), "code"); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("Connect after Cancel err = %v, want ErrStateNotFound", err)
	}
}

func TestDisconnectWithUnreadableToken(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, api, store := newTestService(t, owner)
	ctx := t.Context()
	// Sealed with another key, as after BELKA_TOKEN_KEY was changed.
	other, err := NewCipher(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := other.Seal("refresh-token")
	if err != nil {
		t.Fatal(err)
	}
	store.accounts[owner.UserID] = account{sealed: sealed, calendarID: "belka-calendar"}

	manually, err := s.Disconnect(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if !manually {
		t.Fatal("Disconnect did not ask to revoke the access by hand")
	}
	if len(api.revoked) != 0 {
		t.Fatalf("revoked = %v, want nothing: the token cannot be read", api.revoked)
	}
	if connected, _ := store.Connected(ctx, owner.UserID); connected {
		t.Fatal("still connected: the user could not connect again")
	}
}
