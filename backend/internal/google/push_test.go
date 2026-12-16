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

type fakePushQueue struct {
	jobs     []PushJob
	finished []uuid.UUID
	retries  map[uuid.UUID]time.Time
	accounts map[uuid.UUID]uuid.UUID // user ID → connection ID
}

func (q *fakePushQueue) ClaimPush(context.Context) (PushJob, error) {
	if len(q.jobs) == 0 {
		return PushJob{}, ErrNoPushJob
	}
	j := q.jobs[0]
	q.jobs = q.jobs[1:]
	return j, nil
}

func (q *fakePushQueue) FinishPush(_ context.Context, j PushJob) error {
	q.finished = append(q.finished, j.ItemID)
	return nil
}

func (q *fakePushQueue) RetryPush(_ context.Context, j PushJob, retryAt time.Time) error {
	q.retries[j.ItemID] = retryAt
	return nil
}

func (q *fakePushQueue) DeleteAccount(_ context.Context, userID, accountID uuid.UUID) (bool, error) {
	if q.accounts[userID] != accountID {
		return false, nil
	}
	delete(q.accounts, userID)
	return true, nil
}

// fakeEvents is the «Belka» calendar: existing holds the IDs of its events.
type fakeEvents struct {
	err      error
	existing map[string]bool
	puts     []Event  // PutEvent calls
	renames  []string // RenameEvent calls that found the event: "ID summary"
	deletes  []string // DeleteEvent calls
}

func (f *fakeEvents) PutEvent(_ context.Context, refreshToken, calendarID string, e Event) error {
	if refreshToken != "refresh-1" || calendarID != "belka-cal" {
		return errors.New("wrong token or calendar")
	}
	f.puts = append(f.puts, e)
	if f.err == nil {
		f.existing[e.ID] = true
	}
	return f.err
}

func (f *fakeEvents) RenameEvent(_ context.Context, refreshToken, calendarID, eventID, summary string) (bool, error) {
	if refreshToken != "refresh-1" || calendarID != "belka-cal" {
		return false, errors.New("wrong token or calendar")
	}
	if f.err != nil || !f.existing[eventID] {
		return false, f.err
	}
	f.renames = append(f.renames, eventID+" "+summary)
	return true, nil
}

func (f *fakeEvents) DeleteEvent(_ context.Context, refreshToken, calendarID, eventID string) error {
	if refreshToken != "refresh-1" || calendarID != "belka-cal" {
		return errors.New("wrong token or calendar")
	}
	if f.err != nil {
		return f.err
	}
	f.deletes = append(f.deletes, eventID)
	delete(f.existing, eventID)
	return nil
}

type pushHarness struct {
	pusher    *Pusher
	queue     *fakePushQueue
	events    *fakeEvents
	messenger *fakeMessenger
	now       time.Time
	user      uuid.UUID
	account   uuid.UUID
	sealed    []byte
}

func newPushHarness(t *testing.T) *pushHarness {
	t.Helper()
	cipher, err := NewCipher(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cipher.Seal("refresh-1")
	if err != nil {
		t.Fatal(err)
	}
	h := &pushHarness{
		events:    &fakeEvents{existing: map[string]bool{}},
		messenger: &fakeMessenger{},
		now:       time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC),
		user:      uuid.New(),
		account:   uuid.New(),
		sealed:    sealed,
	}
	h.queue = &fakePushQueue{retries: map[uuid.UUID]time.Time{}, accounts: map[uuid.UUID]uuid.UUID{h.user: h.account}}
	h.pusher = NewPusher(h.queue, h.events, cipher, h.messenger, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.pusher.now = func() time.Time { return h.now }
	return h
}

// job is an open timed item of the harness's user.
func (h *pushHarness) job() PushJob {
	itemID := uuid.New()
	return PushJob{
		ItemID: itemID, UserID: h.user, TelegramID: 42, Locale: i18n.EN, Timezone: "Asia/Tbilisi",
		Content: "dentist", DueAt: h.now.Add(24 * time.Hour), EventID: strings.ReplaceAll(itemID.String(), "-", ""),
		AccountID: h.account, CalendarID: "belka-cal", SealedToken: h.sealed,
	}
}

func (h *pushHarness) run(t *testing.T, jobs ...PushJob) {
	t.Helper()
	h.queue.jobs = jobs
	h.pusher.drain(t.Context())
}

func TestPushOpenItem(t *testing.T) {
	h := newPushHarness(t)
	j := h.job()
	h.run(t, j)

	if len(h.events.puts) != 1 {
		t.Fatalf("puts = %v, want one", h.events.puts)
	}
	e := h.events.puts[0]
	if e.ID != j.EventID || e.Summary != "dentist" || !e.Start.Equal(j.DueAt) || e.AllDay || e.Location.String() != "Asia/Tbilisi" {
		t.Fatalf("event = %+v", e)
	}
	if len(h.queue.finished) != 1 || h.queue.finished[0] != j.ItemID {
		t.Fatalf("finished = %v, want the item", h.queue.finished)
	}
}

func TestPushCompletedItem(t *testing.T) {
	h := newPushHarness(t)
	pushed := h.job()
	pushed.Completed = true
	// Google has its event, even if the push that made it lost its reply.
	h.events.existing[pushed.EventID] = true
	fromGoogle := h.job()
	fromGoogle.Completed = true
	fromGoogle.EventID = "made_in_google_20261216T090000Z" // an event the user created in Google
	h.events.existing[fromGoogle.EventID] = true
	never := h.job()
	never.Completed = true // done before it ever reached Google

	h.run(t, pushed, fromGoogle, never)

	if len(h.events.puts) != 0 {
		t.Fatalf("puts = %+v: a completed item must not create or overwrite an event", h.events.puts)
	}
	want := []string{pushed.EventID + " ✓ dentist", fromGoogle.EventID + " ✓ dentist"}
	if strings.Join(h.events.renames, "|") != strings.Join(want, "|") {
		t.Fatalf("renames = %q, want %q", h.events.renames, want)
	}
	if len(h.queue.finished) != 3 {
		t.Fatalf("finished = %v, want all items", h.queue.finished)
	}
}

func TestPushDeletesTheEventOfAnItemMovedOutOfTheCalendar(t *testing.T) {
	h := newPushHarness(t)
	j := h.job()
	j.Removed, j.DueAt = true, time.Time{}
	h.events.existing[j.EventID] = true

	h.run(t, j)

	if len(h.events.deletes) != 1 || h.events.deletes[0] != j.EventID || h.events.existing[j.EventID] {
		t.Fatalf("deletes = %v, want the item's event", h.events.deletes)
	}
	if len(h.events.puts) != 0 || len(h.events.renames) != 0 {
		t.Fatalf("puts %v, renames %v: a removed item's event is only deleted", h.events.puts, h.events.renames)
	}
	if len(h.queue.finished) != 1 {
		t.Fatalf("finished = %v", h.queue.finished)
	}
}

func TestPushRetriesWithGrowingDelay(t *testing.T) {
	h := newPushHarness(t)
	h.events.err = errors.New("google is down")
	first := h.job()
	tenth := h.job()
	tenth.Attempts = 9
	many := h.job()
	many.Attempts = 500

	h.run(t, first, tenth, many)

	for _, c := range []struct {
		job  PushJob
		want time.Duration
	}{{first, time.Minute}, {tenth, 10 * time.Minute}, {many, time.Hour}} {
		if got := h.queue.retries[c.job.ItemID].Sub(h.now); got != c.want {
			t.Errorf("attempt %d retried after %v, want %v", c.job.Attempts+1, got, c.want)
		}
	}
	if len(h.queue.finished) != 0 || len(h.messenger.sent) != 0 {
		t.Fatalf("finished = %v, sent = %v; want only retries", h.queue.finished, h.messenger.sent)
	}
}

func TestPushAccessLostDisconnectsOnce(t *testing.T) {
	h := newPushHarness(t)
	h.events.err = ErrAccessLost

	h.run(t, h.job(), h.job()) // the second item was claimed before the account was forgotten

	if _, ok := h.queue.accounts[h.user]; ok {
		t.Fatal("the connection Google refused is kept")
	}
	if len(h.messenger.sent) != 1 || h.messenger.sent[0].text != i18n.T(i18n.EN, i18n.GoogleLost) {
		t.Fatalf("sent = %+v, want one GoogleLost message", h.messenger.sent)
	}
	if len(h.queue.retries) != 0 {
		t.Fatalf("retries = %v: a lost connection is not retried", h.queue.retries)
	}
}

func TestPushUnreadableTokenDisconnects(t *testing.T) {
	h := newPushHarness(t)
	j := h.job()
	j.SealedToken = []byte("sealed with a lost key, long enough for a nonce")

	h.run(t, j)

	if len(h.events.puts) != 0 {
		t.Fatal("pushed without a readable token")
	}
	if len(h.messenger.sent) != 1 || !strings.Contains(h.messenger.sent[0].text, i18n.T(i18n.EN, i18n.GoogleRevokeManually)) {
		t.Fatalf("sent = %+v, want GoogleLost with the manual revoke hint", h.messenger.sent)
	}
}
