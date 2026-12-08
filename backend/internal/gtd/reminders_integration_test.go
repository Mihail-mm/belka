//go:build integration

package gtd

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

// wakes counts Scheduler.Wake calls.
type wakes struct{ n atomic.Int32 }

func (w *wakes) Wake() { w.n.Add(1) }

// pendingReminders returns the fire times of the item's unsent due reminders.
func pendingReminders(t *testing.T, pool *pgxpool.Pool, itemID uuid.UUID) []time.Time {
	t.Helper()
	return pending(t, pool, itemID, "item_due")
}

// pendingFollowups returns the fire times of the item's unsent follow-ups.
func pendingFollowups(t *testing.T, pool *pgxpool.Pool, itemID uuid.UUID) []time.Time {
	t.Helper()
	return pending(t, pool, itemID, "waiting_followup")
}

func pending(t *testing.T, pool *pgxpool.Pool, itemID uuid.UUID, kind string) []time.Time {
	t.Helper()
	rows, err := pool.Query(t.Context(),
		`SELECT fire_at FROM reminders WHERE item_id = $1 AND kind = $2 AND sent_at IS NULL ORDER BY fire_at`, itemID, kind)
	if err != nil {
		t.Fatal(err)
	}
	var out []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			t.Fatal(err)
		}
		out = append(out, at)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCalendarItemGetsAReminder(t *testing.T) {
	pool := postgrestest.Open(t)
	w := &wakes{}
	s := NewService(pool, w)
	user := newUser(t, pool) // timezone Asia/Tbilisi (UTC+4)
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}

	timed := time.Date(2027, 1, 15, 14, 30, 0, 0, tbilisi)
	id := clarified(t, s, user, "dentist", Calendar{DueAt: timed})
	if got := pendingReminders(t, pool, id); len(got) != 1 || !got[0].Equal(timed) {
		t.Fatalf("timed item reminders = %v, want one at %v", got, timed)
	}

	// An all-day item is reminded at 09:00 of its day in the user's timezone.
	allDay := clarified(t, s, user, "passport", Calendar{DueAt: time.Date(2027, 1, 16, 0, 0, 0, 0, tbilisi), AllDay: true})
	want := time.Date(2027, 1, 16, 9, 0, 0, 0, tbilisi)
	if got := pendingReminders(t, pool, allDay); len(got) != 1 || !got[0].Equal(want) {
		t.Fatalf("all-day item reminders = %v, want one at %v", got, want)
	}

	if n := w.n.Load(); n != 2 {
		t.Fatalf("scheduler woken %d times, want 2 (once per calendar item)", n)
	}

	clarified(t, s, user, "idea", Someday{})
	if n := w.n.Load(); n != 2 {
		t.Fatalf("a non-calendar decision woke the scheduler (%d wakes)", n)
	}
}

func TestCompletingCancelsTheReminder(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	id := clarified(t, s, user, "dentist", Calendar{DueAt: time.Now().Add(24 * time.Hour)})

	if err := s.Complete(t.Context(), user, id); err != nil {
		t.Fatal(err)
	}
	if got := pendingReminders(t, pool, id); len(got) != 0 {
		t.Fatalf("reminders after completion = %v, want none", got)
	}
}

func TestWaitingItemGetsAFollowup(t *testing.T) {
	pool := postgrestest.Open(t)
	w := &wakes{}
	s := NewService(pool, w)
	ctx := t.Context()
	user := newUser(t, pool) // timezone Asia/Tbilisi (UTC+4)
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}

	expected := time.Date(2027, 1, 20, 0, 0, 0, 0, tbilisi)
	id := clarified(t, s, user, "report", Waiting{For: "Nino", ExpectedAt: expected})
	if got, want := pendingFollowups(t, pool, id), time.Date(2027, 1, 20, 9, 0, 0, 0, tbilisi); len(got) != 1 || !got[0].Equal(want) {
		t.Fatalf("follow-ups = %v, want one at %v", got, want)
	}
	if n := w.n.Load(); n != 1 {
		t.Fatalf("scheduler woken %d times, want 1", n)
	}

	// Without an expected date there is no follow-up.
	keys := clarified(t, s, user, "keys", Waiting{For: "Ana"})
	if got := pendingFollowups(t, pool, keys); len(got) != 0 {
		t.Fatalf("follow-ups without a date = %v, want none", got)
	}
	if n := w.n.Load(); n != 1 {
		t.Fatalf("a waiting item without a date woke the scheduler (%d wakes)", n)
	}

	entries, _, err := s.ListPage(ctx, user, ListWaiting, 0, 10)
	if err != nil || len(entries) != 2 {
		t.Fatalf("waiting = %+v, %v; want two items", entries, err)
	}
	if e := entries[0]; e.ID != id || e.WaitingFor != "Nino" || !e.WaitingExpectedAt.Equal(expected) {
		t.Errorf("first = %+v, want report for Nino expected %v", e, expected)
	}
	if e := entries[1]; e.ID != keys || !e.WaitingExpectedAt.IsZero() {
		t.Errorf("second = %+v, want keys without an expected date", e)
	}
}

func TestSetWaitingExpected(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2027, 2, d, 0, 0, 0, 0, tbilisi) }
	at9 := func(d int) time.Time { return time.Date(2027, 2, d, 9, 0, 0, 0, tbilisi) }
	id := clarified(t, s, user, "report", Waiting{For: "Nino", ExpectedAt: day(1)})

	for range 2 { // a double tap
		if err := s.SetWaitingExpected(ctx, user, id, day(4)); err != nil {
			t.Fatal(err)
		}
	}
	if got := pendingFollowups(t, pool, id); len(got) != 1 || !got[0].Equal(at9(4)) {
		t.Fatalf("follow-ups = %v, want one at %v", got, at9(4))
	}

	// After the follow-up is sent, snoozing schedules a new one.
	if _, err := pool.Exec(ctx, `UPDATE reminders SET sent_at = now() WHERE item_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWaitingExpected(ctx, user, id, day(8)); err != nil {
		t.Fatal(err)
	}
	if got := pendingFollowups(t, pool, id); len(got) != 1 || !got[0].Equal(at9(8)) {
		t.Fatalf("follow-ups after a sent one = %v, want one at %v", got, at9(8))
	}

	if err := s.SetWaitingExpected(ctx, newUser(t, pool), id, day(9)); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("another user's item: got %v, want ErrNotOpen", err)
	}
	next := clarified(t, s, user, "call", Next{ContextID: firstContext(t, s, user)})
	if err := s.SetWaitingExpected(ctx, user, next, day(9)); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("a next action: got %v, want ErrNotOpen", err)
	}
	if err := s.SetWaitingExpected(ctx, user, id, time.Time{}); err == nil {
		t.Fatal("no date: want an error")
	}

	if err := s.Complete(ctx, user, id); err != nil {
		t.Fatal(err)
	}
	if got := pendingFollowups(t, pool, id); len(got) != 0 {
		t.Fatalf("follow-ups after completion = %v, want none", got)
	}
	if err := s.SetWaitingExpected(ctx, user, id, day(9)); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("a done item: got %v, want ErrNotOpen", err)
	}
}
