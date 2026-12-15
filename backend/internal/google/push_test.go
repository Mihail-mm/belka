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

type finished struct {
	itemID uuid.UUID
	synced bool
}

type fakePushQueue struct {
	jobs     []PushJob
	finished []finished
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

func (q *fakePushQueue) FinishPush(_ context.Context, j PushJob, synced bool) error {
	q.finished = append(q.finished, finished{j.ItemID, synced})
	return nil
}

func (q *fakePushQueue) RetryPush(_ context.Context, itemID uuid.UUID, retryAt time.Time) error {
	q.retries[itemID] = retryAt
	return nil
}

func (q *fakePushQueue) DeleteAccount(_ context.Context, userID, accountID uuid.UUID) (bool, error) {
	if q.accounts[userID] != accountID {
		return false, nil
	}
	delete(q.accounts, userID)
	return true, nil
}

type fakeEvents struct {
	err  error
	puts []Event
}

func (f *fakeEvents) PutEvent(_ context.Context, refreshToken, calendarID string, e Event) error {
	if refreshToken != "refresh-1" || calendarID != "belka-cal" {
		return errors.New("wrong token or calendar")
	}
	f.puts = append(f.puts, e)
	return f.err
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
		events:    &fakeEvents{},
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
	return PushJob{
		ItemID: uuid.New(), UserID: h.user, TelegramID: 42, Locale: i18n.EN, Timezone: "Asia/Tbilisi",
		Content: "dentist", DueAt: h.now.Add(24 * time.Hour),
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
	if e.ID != EventID(j.ItemID) || e.Summary != "dentist" || !e.Start.Equal(j.DueAt) || e.AllDay || e.Location.String() != "Asia/Tbilisi" {
		t.Fatalf("event = %+v", e)
	}
	if len(h.queue.finished) != 1 || h.queue.finished[0] != (finished{j.ItemID, true}) {
		t.Fatalf("finished = %v, want the item synced", h.queue.finished)
	}
}

func TestPushCompletedItem(t *testing.T) {
	h := newPushHarness(t)
	synced := h.job()
	synced.Completed, synced.Synced = true, true
	never := h.job()
	never.Completed = true // done before it ever reached Google

	h.run(t, synced, never)

	if len(h.events.puts) != 1 || h.events.puts[0].Summary != "✓ dentist" {
		t.Fatalf("puts = %+v, want only the synced item marked done", h.events.puts)
	}
	want := []finished{{synced.ItemID, true}, {never.ItemID, false}}
	if len(h.queue.finished) != 2 || h.queue.finished[0] != want[0] || h.queue.finished[1] != want[1] {
		t.Fatalf("finished = %v, want %v", h.queue.finished, want)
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
