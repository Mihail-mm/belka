//go:build integration

package settings

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

type wakes struct{ n int }

func (w *wakes) Wake() { w.n++ }

func newUser(t *testing.T, pool *pgxpool.Pool) identity.User {
	t.Helper()
	u, err := identity.NewService(pool).RegisterTelegram(t.Context(), rand.Int64(), i18n.RU)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	return u
}

func calendar(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, d gtd.Calendar) uuid.UUID {
	t.Helper()
	g := gtd.NewService(pool, &wakes{})
	id, err := g.CaptureText(t.Context(), userID, "x")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Clarify(t.Context(), userID, id, d); err != nil {
		t.Fatal(err)
	}
	return id
}

func dueAndReminder(t *testing.T, pool *pgxpool.Pool, itemID uuid.UUID) (due, fire time.Time) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `
		SELECT i.due_at, r.fire_at FROM items i JOIN reminders r ON r.item_id = i.id
		WHERE i.id = $1 AND r.sent_at IS NULL`, itemID,
	).Scan(&due, &fire); err != nil {
		t.Fatal(err)
	}
	return due, fire
}

func TestSetLocale(t *testing.T) {
	pool := postgrestest.Open(t)
	u := newUser(t, pool)
	if err := NewService(pool, &wakes{}).SetLocale(t.Context(), u.ID, i18n.EN); err != nil {
		t.Fatal(err)
	}
	var locale string
	if err := pool.QueryRow(t.Context(), `SELECT locale FROM users WHERE id = $1`, u.ID).Scan(&locale); err != nil || locale != "en" {
		t.Fatalf("locale = %q, %v; want en", locale, err)
	}
}

func TestSetTimezoneRejectsUnknown(t *testing.T) {
	pool := postgrestest.Open(t)
	u := newUser(t, pool)
	s := NewService(pool, &wakes{})
	for _, tz := range []string{"", "Local", "Mars/Olympus", "europe/moscow+3"} {
		if err := s.SetTimezone(t.Context(), u.ID, tz); !errors.Is(err, ErrUnknownTimezone) {
			t.Fatalf("SetTimezone(%q) = %v, want ErrUnknownTimezone", tz, err)
		}
	}
}

// All-day items keep their date in the new timezone; timed items keep their moment.
func TestSetTimezoneMovesAllDayItems(t *testing.T) {
	pool := postgrestest.Open(t)
	u := newUser(t, pool) // Asia/Tbilisi
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	moscow, _ := time.LoadLocation("Europe/Moscow")

	allDay := calendar(t, pool, u.ID, gtd.Calendar{DueAt: time.Date(2027, 2, 10, 0, 0, 0, 0, tbilisi), AllDay: true})
	timedAt := time.Date(2027, 2, 10, 14, 30, 0, 0, tbilisi)
	timed := calendar(t, pool, u.ID, gtd.Calendar{DueAt: timedAt})

	w := &wakes{}
	if err := NewService(pool, w).SetTimezone(t.Context(), u.ID, "Europe/Moscow"); err != nil {
		t.Fatal(err)
	}

	due, fire := dueAndReminder(t, pool, allDay)
	if want := time.Date(2027, 2, 10, 0, 0, 0, 0, moscow); !due.Equal(want) {
		t.Errorf("all-day due = %v, want %v (same date in Moscow)", due, want)
	}
	if want := time.Date(2027, 2, 10, 9, 0, 0, 0, moscow); !fire.Equal(want) {
		t.Errorf("all-day reminder = %v, want %v", fire, want)
	}
	due, fire = dueAndReminder(t, pool, timed)
	if !due.Equal(timedAt) || !fire.Equal(timedAt) {
		t.Errorf("timed item = %v, reminder %v; want both unchanged at %v", due, fire, timedAt)
	}
	if w.n != 1 {
		t.Errorf("scheduler woken %d times, want 1", w.n)
	}

	var tz string
	if err := pool.QueryRow(t.Context(), `SELECT timezone FROM users WHERE id = $1`, u.ID).Scan(&tz); err != nil || tz != "Europe/Moscow" {
		t.Fatalf("timezone = %q, %v", tz, err)
	}
}
