package google

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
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
	created     int
	deleted     []string
	// duringExchange runs inside Exchange, to overlap another sign-in with this one.
	duringExchange func()
	calendarCtxErr error // the context's error when CreateCalendar was called
}

func (f *fakeAPI) AuthURL(state string) string { return "https://accounts.example/auth?state=" + state }

func (f *fakeAPI) Exchange(_ context.Context, code string) (string, error) {
	if f.duringExchange != nil {
		f.duringExchange()
	}
	if f.exchangeErr != nil {
		return "", f.exchangeErr
	}
	return "refresh-" + code, nil
}

func (f *fakeAPI) CreateCalendar(ctx context.Context, _, timezone string) (string, error) {
	f.calendarCtxErr = ctx.Err()
	f.calendarTZ = timezone
	f.created++
	if f.created == 1 {
		return "belka-calendar", nil
	}
	return fmt.Sprintf("belka-calendar-%d", f.created), nil
}

func (f *fakeAPI) DeleteCalendar(_ context.Context, _, calendarID string) error {
	f.deleted = append(f.deleted, calendarID)
	return nil
}

func (f *fakeAPI) Revoke(_ context.Context, refreshToken string) error {
	f.revoked = append(f.revoked, refreshToken)
	return nil
}

type fakeStore struct {
	owners   map[uuid.UUID]Owner
	states   map[string]uuid.UUID
	expiry   map[string]time.Time
	accounts map[uuid.UUID]Account
	// saveErrs fail the next SaveAccount calls, one each; with saveCommits a failing
	// call saves the account first, like a reply lost after the commit.
	saveErrs    []error
	saveCommits bool
}

func newFakeStore(owners ...Owner) *fakeStore {
	s := &fakeStore{
		owners:   map[uuid.UUID]Owner{},
		states:   map[string]uuid.UUID{},
		expiry:   map[string]time.Time{},
		accounts: map[uuid.UUID]Account{},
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

func (s *fakeStore) SaveAccount(_ context.Context, userID uuid.UUID, sealed []byte, calendarID string) (bool, error) {
	var saveErr error
	if len(s.saveErrs) > 0 {
		saveErr, s.saveErrs = s.saveErrs[0], s.saveErrs[1:]
	}
	if saveErr != nil && !s.saveCommits {
		return false, saveErr
	}
	if _, ok := s.accounts[userID]; ok {
		return false, saveErr
	}
	s.accounts[userID] = Account{ID: uuid.New(), CalendarID: calendarID, SealedToken: sealed}
	return saveErr == nil, saveErr
}

func (s *fakeStore) Account(_ context.Context, userID uuid.UUID) (Account, error) {
	a, ok := s.accounts[userID]
	if !ok {
		return Account{}, ErrNotConnected
	}
	return a, nil
}

func (s *fakeStore) DeleteAccount(_ context.Context, userID, accountID uuid.UUID) (bool, error) {
	a, ok := s.accounts[userID]
	if !ok || a.ID != accountID {
		return false, nil
	}
	delete(s.accounts, userID)
	return true, nil
}

// connect connects owner through a fresh link and returns the connection ID.
func connect(t *testing.T, s *Service, owner Owner) uuid.UUID {
	t.Helper()
	url, err := s.ConnectURL(t.Context(), owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(t.Context(), stateOf(t, url), "code"); err != nil {
		t.Fatal(err)
	}
	id, ok, err := s.Connection(t.Context(), owner.UserID)
	if err != nil || !ok {
		t.Fatalf("Connection = %v, %v after Connect", ok, err)
	}
	return id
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
	if a.CalendarID != "belka-calendar" {
		t.Fatalf("calendar ID = %q", a.CalendarID)
	}
	if token, err := s.cipher.Open(a.SealedToken); err != nil || token != "refresh-code" {
		t.Fatalf("stored token opens to %q, %v; want the refresh token", token, err)
	}
	if strings.Contains(string(a.SealedToken), "refresh-code") {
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
	s, api, _ := newTestService(t, owner)
	ctx := t.Context()
	id := connect(t, s, owner)

	if manually, err := s.Disconnect(ctx, owner.UserID, id); err != nil || manually {
		t.Fatalf("Disconnect = %v, %v; want revoked by Belka", manually, err)
	}
	if len(api.revoked) != 1 || api.revoked[0] != "refresh-code" {
		t.Fatalf("revoked = %v, want the refresh token", api.revoked)
	}
	if _, ok, _ := s.Connection(ctx, owner.UserID); ok {
		t.Fatal("still connected after Disconnect")
	}

	if _, err := s.Disconnect(ctx, owner.UserID, id); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("second Disconnect err = %v, want ErrNotConnected", err)
	}
	if len(api.revoked) != 1 {
		t.Fatal("second Disconnect revoked again")
	}
}

func TestDisconnectOldConnectionKeepsNewOne(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, api, _ := newTestService(t, owner)
	ctx := t.Context()
	old := connect(t, s, owner)
	if _, err := s.Disconnect(ctx, owner.UserID, old); err != nil {
		t.Fatal(err)
	}
	current := connect(t, s, owner)

	if _, err := s.Disconnect(ctx, owner.UserID, old); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Disconnect of the old connection err = %v, want ErrNotConnected", err)
	}
	if id, ok, _ := s.Connection(ctx, owner.UserID); !ok || id != current {
		t.Fatal("an old button disconnected the new connection")
	}
	if len(api.revoked) != 1 {
		t.Fatalf("revoked = %v, want only the old token", api.revoked)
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
	id := uuid.New()
	store.accounts[owner.UserID] = Account{ID: id, CalendarID: "belka-calendar", SealedToken: sealed}

	manually, err := s.Disconnect(ctx, owner.UserID, id)
	if err != nil {
		t.Fatal(err)
	}
	if !manually {
		t.Fatal("Disconnect did not ask to revoke the access by hand")
	}
	if len(api.revoked) != 0 {
		t.Fatalf("revoked = %v, want nothing: the token cannot be read", api.revoked)
	}
	if _, ok, _ := s.Connection(ctx, owner.UserID); ok {
		t.Fatal("still connected: the user could not connect again")
	}
}

func TestOverlappingSignInsKeepOneCalendar(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, api, store := newTestService(t, owner)
	ctx := t.Context()

	first, err := s.ConnectURL(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	// While link A's sign-in talks to Google, the user takes link B and finishes it.
	api.duringExchange = func() {
		api.duringExchange = nil
		second, err := s.ConnectURL(ctx, owner.UserID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Connect(ctx, stateOf(t, second), "b"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Connect(ctx, stateOf(t, first), "a"); !errors.Is(err, ErrAlreadyConnected) {
		t.Fatalf("the late sign-in err = %v, want ErrAlreadyConnected", err)
	}

	if got := store.accounts[owner.UserID].CalendarID; got != "belka-calendar" {
		t.Fatalf("connected calendar = %q, want B's, saved first", got)
	}
	if len(api.deleted) != 1 || api.deleted[0] != "belka-calendar-2" {
		t.Fatalf("deleted calendars = %v, want A's [belka-calendar-2]", api.deleted)
	}
	if len(api.revoked) != 0 {
		t.Fatalf("revoked = %v: revoking would cut B's access too", api.revoked)
	}
}

func TestConnectSaveFails(t *testing.T) {
	saveErr := errors.New("database is down")
	tests := []struct {
		name          string
		saveErrs      []error
		saveCommits   bool
		wantConnected bool
	}{
		{name: "the retry saves", saveErrs: []error{saveErr}, wantConnected: true},
		{name: "the first save committed, its reply was lost", saveErrs: []error{saveErr}, saveCommits: true, wantConnected: true},
		{name: "both fail: the calendar is kept", saveErrs: []error{saveErr, saveErr}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
			s, api, store := newTestService(t, owner)
			store.saveErrs, store.saveCommits = tt.saveErrs, tt.saveCommits
			url, err := s.ConnectURL(t.Context(), owner.UserID)
			if err != nil {
				t.Fatal(err)
			}

			_, err = s.Connect(t.Context(), stateOf(t, url), "code")
			if tt.wantConnected && err != nil {
				t.Fatalf("Connect err = %v, want connected", err)
			}
			if !tt.wantConnected && !errors.Is(err, saveErr) {
				t.Fatalf("Connect err = %v, want the save error", err)
			}
			if len(api.deleted) != 0 {
				t.Fatalf("deleted calendars = %v, want none", api.deleted)
			}
		})
	}
}

func TestConnectFinishesAfterTheBrowserLeaves(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "UTC"}
	s, api, store := newTestService(t, owner)
	url, err := s.ConnectURL(t.Context(), owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	api.duringExchange = cancel // the user closes the tab while Belka talks to Google

	if _, err := s.Connect(ctx, stateOf(t, url), "code"); err != nil {
		t.Fatal(err)
	}
	if api.calendarCtxErr != nil {
		t.Fatalf("the calendar was created with a dead context: %v", api.calendarCtxErr)
	}
	if _, ok := store.accounts[owner.UserID]; !ok {
		t.Fatal("the account was not saved")
	}
}
