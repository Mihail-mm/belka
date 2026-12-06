//go:build integration

package gtd

import (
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

// pendingReminders returns the fire times of the item's unsent reminders.
func pendingReminders(t *testing.T, pool *pgxpool.Pool, itemID uuid.UUID) []time.Time {
	t.Helper()
	rows, err := pool.Query(t.Context(),
		`SELECT fire_at FROM reminders WHERE item_id = $1 AND kind = 'item_due' AND sent_at IS NULL`, itemID)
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
