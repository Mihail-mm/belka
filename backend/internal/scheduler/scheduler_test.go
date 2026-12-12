package scheduler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

var t0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

type stored struct {
	Reminder
	fireAt  time.Time
	sent    bool
	blocked bool
}

// fakeStore keeps reminders in memory; failMarkSent simulates a database error.
type fakeStore struct {
	mu           sync.Mutex
	reminders    []*stored
	failMarkSent bool
}

func (f *fakeStore) add(fireAt time.Time) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.reminders = append(f.reminders, &stored{Reminder: Reminder{ID: id}, fireAt: fireAt})
	return id
}

func (f *fakeStore) get(id uuid.UUID) stored {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.reminders {
		if r.ID == id {
			return *r
		}
	}
	panic("no reminder " + id.String())
}

func (f *fakeStore) NextFireAt(context.Context) (time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var next time.Time
	ok := false
	for _, r := range f.reminders {
		if !r.sent && (!ok || r.fireAt.Before(next)) {
			next, ok = r.fireAt, true
		}
	}
	return next, ok, nil
}

func (f *fakeStore) Due(_ context.Context, now time.Time, limit int) ([]Reminder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Reminder
	for _, r := range f.reminders {
		if !r.sent && !r.fireAt.After(now) && len(out) < limit {
			out = append(out, r.Reminder)
		}
	}
	return out, nil
}

func (f *fakeStore) update(id uuid.UUID, change func(*stored)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.reminders {
		if r.ID == id {
			change(r)
			return nil
		}
	}
	return errors.New("not found")
}

func (f *fakeStore) MarkSent(_ context.Context, id uuid.UUID) error {
	if f.failMarkSent {
		return errors.New("database is down")
	}
	return f.update(id, func(r *stored) { r.sent = true })
}

func (f *fakeStore) MarkBlocked(_ context.Context, id uuid.UUID) error {
	return f.update(id, func(r *stored) { r.sent, r.blocked = true, true })
}

func (f *fakeStore) Postpone(_ context.Context, id uuid.UUID, until time.Time) error {
	return f.update(id, func(r *stored) { r.fireAt = until })
}

// fakeNotifier records sent reminders and fails with errFor[id] if set.
type fakeNotifier struct {
	mu     sync.Mutex
	sent   []uuid.UUID
	errFor map[uuid.UUID]error
	notify chan uuid.UUID // receives every successful send, if not nil
}

func (f *fakeNotifier) Notify(_ context.Context, r Reminder) error {
	f.mu.Lock()
	err := f.errFor[r.ID]
	if err == nil {
		f.sent = append(f.sent, r.ID)
	}
	f.mu.Unlock()
	if err == nil && f.notify != nil {
		f.notify <- r.ID
	}
	return err
}

func newScheduler(store Store, now time.Time) *Scheduler {
	s := New(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return now }
	return s
}

func TestTickDeliversDueRemindersAndSleepsUntilTheNext(t *testing.T) {
	store := &fakeStore{}
	due := store.add(t0.Add(-time.Minute))
	later := store.add(t0.Add(2 * time.Hour))
	n := &fakeNotifier{}

	wait := newScheduler(store, t0).tick(t.Context(), n)

	if !store.get(due).sent || store.get(later).sent {
		t.Fatalf("sent: due %v, later %v; want only the due one", store.get(due).sent, store.get(later).sent)
	}
	if wait != 2*time.Hour {
		t.Fatalf("wait = %v, want 2h until the next reminder", wait)
	}
}

func TestTickWithoutRemindersSleepsUntilWake(t *testing.T) {
	if wait := newScheduler(&fakeStore{}, t0).tick(t.Context(), &fakeNotifier{}); wait != -1 {
		t.Fatalf("wait = %v, want -1", wait)
	}
}

func TestDeliveryOutcomes(t *testing.T) {
	store := &fakeStore{}
	blocked := store.add(t0)
	failing := store.add(t0)
	n := &fakeNotifier{errFor: map[uuid.UUID]error{
		blocked: ErrRecipientGone,
		failing: errors.New("telegram is down"),
	}}

	wait := newScheduler(store, t0).tick(t.Context(), n)

	if r := store.get(blocked); !r.sent || !r.blocked {
		t.Fatalf("blocked user's reminder = %+v, want marked sent and blocked", r)
	}
	if r := store.get(failing); r.sent || !r.fireAt.Equal(t0.Add(retryDelay)) {
		t.Fatalf("failed reminder = %+v, want postponed by %v", r, retryDelay)
	}
	if wait != retryDelay {
		t.Fatalf("wait = %v, want %v until the retry", wait, retryDelay)
	}
}

// A reminder that cannot be marked sent must not be sent again in a tight loop.
func TestDatabaseErrorStopsSendingAndRetriesLater(t *testing.T) {
	store := &fakeStore{failMarkSent: true}
	store.add(t0)
	store.add(t0)
	n := &fakeNotifier{}

	wait := newScheduler(store, t0).tick(t.Context(), n)

	if len(n.sent) != 1 {
		t.Fatalf("sent %d reminders, want 1: sending must stop on the database error", len(n.sent))
	}
	if wait != retryDelay {
		t.Fatalf("wait = %v, want %v", wait, retryDelay)
	}
}

func TestRunDeliversOnStartAndAfterWake(t *testing.T) {
	store := &fakeStore{}
	first := store.add(t0)
	n := &fakeNotifier{notify: make(chan uuid.UUID, 1)}
	s := newScheduler(store, t0)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, n)
	}()

	if got := <-n.notify; got != first {
		t.Fatalf("delivered %v on start, want %v", got, first)
	}

	second := store.add(t0) // added while the scheduler sleeps with nothing to do
	s.Wake()
	select {
	case got := <-n.notify:
		if got != second {
			t.Fatalf("delivered %v after Wake, want %v", got, second)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Wake did not deliver the new reminder")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}

type panickingNotifier struct{}

func (panickingNotifier) Notify(context.Context, Reminder) error { panic("bad reminder") }

// A reminder whose message panics is retried later; it does not crash the scheduler.
func TestPanicWhileSendingPostponesTheReminder(t *testing.T) {
	store := &fakeStore{}
	id := store.add(t0)

	wait := newScheduler(store, t0).tick(t.Context(), panickingNotifier{})

	if r := store.get(id); r.sent || !r.fireAt.Equal(t0.Add(retryDelay)) {
		t.Fatalf("reminder = %+v, want postponed by %v", r, retryDelay)
	}
	if wait != retryDelay {
		t.Fatalf("wait = %v, want %v", wait, retryDelay)
	}
}
