package google

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

type fakePullStore struct {
	jobs     []PullJob
	missing  map[string][]string // calendar → event IDs MissingEvents returns
	batches  []PullBatch
	changed  bool
	accounts map[uuid.UUID]uuid.UUID // user ID → connection ID
	owner    Owner                   // of ClaimUserPull's job
	sealed   []byte
}

func (s *fakePullStore) ClaimPull(context.Context) (PullJob, error) {
	if len(s.jobs) == 0 {
		return PullJob{}, ErrNoPullJob
	}
	j := s.jobs[0]
	s.jobs = s.jobs[1:]
	return j, nil
}

// ClaimUserPull serves the user's connected account as h.job.
func (s *fakePullStore) ClaimUserPull(_ context.Context, userID uuid.UUID) (PullJob, error) {
	accountID, ok := s.accounts[userID]
	if !ok {
		return PullJob{}, ErrNotConnected
	}
	return PullJob{AccountID: accountID, Owner: s.owner, CalendarID: "belka-cal", SealedToken: s.sealed}, nil
}

func (s *fakePullStore) MissingEvents(_ context.Context, b PullBatch) ([]string, error) {
	return s.missing[b.Calendar], nil
}

func (s *fakePullStore) ApplyPull(_ context.Context, b PullBatch) (bool, error) {
	s.batches = append(s.batches, b)
	return s.changed, nil
}

func (s *fakePullStore) DeleteAccount(_ context.Context, userID, accountID uuid.UUID) (bool, error) {
	if s.accounts[userID] != accountID {
		return false, nil
	}
	delete(s.accounts, userID)
	return true, nil
}

// fakeCalendars serves the events of the «Belka» calendar ("belka-cal") and the main one.
type fakeCalendars struct {
	err     error
	events  map[string][]RemoteEvent // Google calendar ID → listed events
	outside map[string]RemoteEvent   // «Belka» events outside the window, by ID
	gets    []string
}

func (f *fakeCalendars) ListEvents(_ context.Context, refreshToken, calendarID string, _, _ time.Time, loc *time.Location) ([]RemoteEvent, error) {
	if refreshToken != "refresh-1" || loc.String() != "Asia/Tbilisi" {
		return nil, errors.New("wrong token or timezone")
	}
	return f.events[calendarID], f.err
}

func (f *fakeCalendars) GetEvent(_ context.Context, refreshToken, calendarID, eventID string, _ *time.Location) (RemoteEvent, bool, error) {
	if refreshToken != "refresh-1" || calendarID != "belka-cal" {
		return RemoteEvent{}, false, errors.New("wrong token or calendar")
	}
	f.gets = append(f.gets, eventID)
	e, ok := f.outside[eventID]
	return e, ok, nil
}

type fakeWaker struct{ woken int }

func (w *fakeWaker) Wake() { w.woken++ }

type pullHarness struct {
	puller    *Puller
	store     *fakePullStore
	calendars *fakeCalendars
	waker     *fakeWaker
	messenger *fakeMessenger
	now       time.Time
	job       PullJob
}

func newPullHarness(t *testing.T) *pullHarness {
	t.Helper()
	cipher, err := NewCipher(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cipher.Seal("refresh-1")
	if err != nil {
		t.Fatal(err)
	}
	h := &pullHarness{
		calendars: &fakeCalendars{events: map[string][]RemoteEvent{}, outside: map[string]RemoteEvent{}},
		waker:     &fakeWaker{},
		messenger: &fakeMessenger{},
		now:       time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
		job: PullJob{
			Owner:     Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.EN, Timezone: "Asia/Tbilisi"},
			AccountID: uuid.New(), CalendarID: "belka-cal", SealedToken: sealed,
		},
	}
	h.store = &fakePullStore{
		missing: map[string][]string{}, accounts: map[uuid.UUID]uuid.UUID{h.job.Owner.UserID: h.job.AccountID},
		owner: h.job.Owner, sealed: sealed,
	}
	h.puller = NewPuller(h.store, h.calendars, cipher, h.waker, h.messenger, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.puller.now = func() time.Time { return h.now }
	return h
}

func (h *pullHarness) run(t *testing.T, jobs ...PullJob) {
	t.Helper()
	h.store.jobs = jobs
	h.puller.drain(t.Context())
}

func TestPullReadsBothCalendars(t *testing.T) {
	h := newPullHarness(t)
	day := h.now.Add(24 * time.Hour)
	h.calendars.events["belka-cal"] = []RemoteEvent{{ID: "b1", Summary: "dentist", Start: day}}
	h.calendars.events["primary"] = []RemoteEvent{{ID: "p1", Start: day}} // no title
	// «moved» went beyond the window, «deleted» is gone from Google.
	h.store.missing[calendarBelka] = []string{"moved", "deleted"}
	moved := RemoteEvent{ID: "moved", Summary: "trip", Start: h.now.AddDate(0, 3, 0)}
	h.calendars.outside["moved"] = moved
	h.store.changed = true

	h.run(t, h.job)

	if len(h.store.batches) != 2 {
		t.Fatalf("batches = %+v, want one per calendar", h.store.batches)
	}
	belka, primary := h.store.batches[0], h.store.batches[1]
	if belka.Calendar != calendarBelka || belka.UserID != h.job.Owner.UserID || belka.AccountID != h.job.AccountID ||
		!belka.FetchedAt.Equal(h.now) || !belka.From.Equal(h.now.Add(-24*time.Hour)) || !belka.To.Equal(h.now.AddDate(0, 0, 30)) {
		t.Fatalf("belka batch = %+v", belka)
	}
	if len(belka.Events) != 2 || belka.Events[0].ID != "b1" || belka.Events[1] != moved {
		t.Fatalf("belka events = %+v, want the listed one and the moved one", belka.Events)
	}
	if strings.Join(h.calendars.gets, ",") != "moved,deleted" {
		t.Fatalf("gets = %v, want each missing event looked up", h.calendars.gets)
	}
	if primary.Calendar != calendarPrimary || len(primary.Events) != 1 || primary.Events[0].Summary != "(no title)" {
		t.Fatalf("primary batch = %+v, want the untitled event named", primary)
	}
	if h.waker.woken != 1 {
		t.Fatalf("woken %d times, want once for the changed reminders", h.waker.woken)
	}
}

func TestPullWithoutChangesDoesNotWake(t *testing.T) {
	h := newPullHarness(t)
	h.run(t, h.job)
	if len(h.store.batches) != 2 || h.waker.woken != 0 {
		t.Fatalf("batches = %d, woken = %d; want both applied and no wake-up", len(h.store.batches), h.waker.woken)
	}
}

func TestPullAccessLostDisconnectsOnce(t *testing.T) {
	h := newPullHarness(t)
	h.calendars.err = ErrAccessLost

	h.run(t, h.job, h.job) // claimed again before it was forgotten

	if _, ok := h.store.accounts[h.job.Owner.UserID]; ok {
		t.Fatal("the connection Google refused is kept")
	}
	if len(h.messenger.sent) != 1 || h.messenger.sent[0].text != i18n.T(i18n.EN, i18n.GoogleLost) {
		t.Fatalf("sent = %+v, want one GoogleLost message", h.messenger.sent)
	}
	if len(h.store.batches) != 0 {
		t.Fatalf("batches = %+v: nothing read, nothing to apply", h.store.batches)
	}
}

func TestPullErrorKeepsConnection(t *testing.T) {
	h := newPullHarness(t)
	h.calendars.err = errors.New("google is down")

	h.run(t, h.job)

	if _, ok := h.store.accounts[h.job.Owner.UserID]; !ok || len(h.messenger.sent) != 0 || len(h.store.batches) != 0 {
		t.Fatalf("accounts = %v, sent = %v, batches = %v; want the pull just skipped", h.store.accounts, h.messenger.sent, h.store.batches)
	}
}

func TestPullUnreadableTokenDisconnects(t *testing.T) {
	h := newPullHarness(t)
	j := h.job
	j.SealedToken = []byte("sealed with a lost key, long enough for a nonce")

	h.run(t, j)

	if len(h.messenger.sent) != 1 || !strings.Contains(h.messenger.sent[0].text, i18n.T(i18n.EN, i18n.GoogleRevokeManually)) {
		t.Fatalf("sent = %+v, want GoogleLost with the manual revoke hint", h.messenger.sent)
	}
}

func TestPullNow(t *testing.T) {
	h := newPullHarness(t)
	h.calendars.events["primary"] = []RemoteEvent{{ID: "p1", Summary: "standup", Start: h.now.Add(time.Hour)}}
	h.store.changed = true

	if err := h.puller.PullNow(t.Context(), h.job.Owner.UserID); err != nil {
		t.Fatal(err)
	}
	if len(h.store.batches) != 2 || len(h.store.batches[1].Events) != 1 || h.waker.woken != 1 {
		t.Fatalf("batches = %+v, woken = %d; want both calendars read and the scheduler woken", h.store.batches, h.waker.woken)
	}

	if err := h.puller.PullNow(t.Context(), uuid.New()); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("PullNow of a user without a connection = %v, want ErrNotConnected", err)
	}
}

func TestPullNowAccessLost(t *testing.T) {
	h := newPullHarness(t)
	h.calendars.err = ErrAccessLost

	if err := h.puller.PullNow(t.Context(), h.job.Owner.UserID); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("PullNow = %v, want ErrNotConnected", err)
	}
	if _, ok := h.store.accounts[h.job.Owner.UserID]; ok || len(h.messenger.sent) != 1 {
		t.Fatalf("accounts = %v, sent = %v; want the connection forgotten and the user told", h.store.accounts, h.messenger.sent)
	}
}
