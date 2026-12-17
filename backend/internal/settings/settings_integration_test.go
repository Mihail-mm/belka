//go:build integration

package settings

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

type wakes struct{ n int }

func (w *wakes) Wake() { w.n++ }

func newUser(t *testing.T, pool *pgxpool.Pool) identity.User {
	t.Helper()
	u, err := identity.NewService(pool, &wakes{}).RegisterTelegram(t.Context(), rand.Int64(), i18n.RU)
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
	// Rituals keep their local time: the daily review is at 21:00 in Moscow now.
	if got, want := pendingRitual(t, pool, u.ID, rituals.KindDaily), rituals.NextDaily(time.Now(), moscow, rituals.Clock{Hour: 21}); !got.Equal(want) {
		t.Errorf("daily review at %v, want %v", got.In(moscow), want.In(moscow))
	}

	var tz string
	if err := pool.QueryRow(t.Context(), `SELECT timezone FROM users WHERE id = $1`, u.ID).Scan(&tz); err != nil || tz != "Europe/Moscow" {
		t.Fatalf("timezone = %q, %v", tz, err)
	}
}

// A waiting item keeps the day its answer is expected; its follow-up moves to 09:00 of it.
func TestSetTimezoneKeepsExpectedDay(t *testing.T) {
	pool := postgrestest.Open(t)
	u := newUser(t, pool) // Asia/Tbilisi
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	moscow, _ := time.LoadLocation("Europe/Moscow")

	g := gtd.NewService(pool, &wakes{})
	id, err := g.CaptureText(t.Context(), u.ID, "report")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Clarify(t.Context(), u.ID, id, gtd.Waiting{For: "Nino", ExpectedAt: time.Date(2027, 2, 10, 0, 0, 0, 0, tbilisi)}); err != nil {
		t.Fatal(err)
	}
	if err := NewService(pool, &wakes{}).SetTimezone(t.Context(), u.ID, "Europe/Moscow"); err != nil {
		t.Fatal(err)
	}

	var expected, fire time.Time
	if err := pool.QueryRow(t.Context(), `
		SELECT i.waiting_expected_at, r.fire_at FROM items i JOIN reminders r ON r.item_id = i.id
		WHERE i.id = $1 AND r.sent_at IS NULL`, id,
	).Scan(&expected, &fire); err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2027, 2, 10, 0, 0, 0, 0, moscow); !expected.Equal(want) {
		t.Errorf("expected = %v, want %v (same date in Moscow)", expected, want)
	}
	if want := time.Date(2027, 2, 10, 9, 0, 0, 0, moscow); !fire.Equal(want) {
		t.Errorf("follow-up = %v, want %v", fire, want)
	}
}

// pendingRitualOK returns the fire time of the user's pending ritual reminder of kind, ok == false if none.
func pendingRitualOK(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, kind string) (time.Time, bool) {
	t.Helper()
	var at time.Time
	err := pool.QueryRow(t.Context(),
		`SELECT fire_at FROM reminders WHERE user_id = $1 AND kind = $2 AND sent_at IS NULL`, userID, kind,
	).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return at, true
}

func pendingRitual(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, kind string) time.Time {
	t.Helper()
	at, ok := pendingRitualOK(t, pool, userID, kind)
	if !ok {
		t.Fatalf("no pending %s", kind)
	}
	return at
}

func TestChangeRituals(t *testing.T) {
	pool := postgrestest.Open(t)
	u := newUser(t, pool)
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	w := &wakes{}
	s := NewService(pool, w)

	got, err := s.Rituals(t.Context(), u.ID)
	want := rituals.Schedule{
		DailyOn: true, DailyAt: rituals.Clock{Hour: 21}, WeeklyOn: true, WeeklyDay: time.Sunday, WeeklyAt: rituals.Clock{Hour: 18},
		MorningOn: true, MorningAt: rituals.Clock{Hour: 8}, EveningOn: true, EveningAt: rituals.Clock{Hour: 21},
	}
	if err != nil || got != want {
		t.Fatalf("Rituals = %+v, %v; want defaults %+v", got, err, want)
	}

	got, err = s.ChangeRituals(t.Context(), u.ID, func(r *rituals.Schedule) {
		r.DailyOn = false
		r.WeeklyDay, r.WeeklyAt = time.Friday, rituals.Clock{Hour: 9, Minute: 30}
		r.MorningAt, r.EveningOn = rituals.Clock{Hour: 7, Minute: 15}, false
	})
	if err != nil {
		t.Fatal(err)
	}
	want.DailyOn, want.WeeklyDay, want.WeeklyAt = false, time.Friday, rituals.Clock{Hour: 9, Minute: 30}
	want.MorningAt, want.EveningOn = rituals.Clock{Hour: 7, Minute: 15}, false
	if got != want {
		t.Fatalf("ChangeRituals = %+v, want %+v", got, want)
	}
	if again, err := s.Rituals(t.Context(), u.ID); err != nil || again != want {
		t.Fatalf("Rituals after change = %+v, %v; want %+v", again, err, want)
	}
	if _, ok := pendingRitualOK(t, pool, u.ID, rituals.KindDaily); ok {
		t.Error("a disabled daily review is still scheduled")
	}
	if at, want := pendingRitual(t, pool, u.ID, rituals.KindWeekly), rituals.NextWeekly(time.Now(), tbilisi, time.Friday, rituals.Clock{Hour: 9, Minute: 30}); !at.Equal(want) {
		t.Errorf("weekly review at %v, want %v", at.In(tbilisi), want.In(tbilisi))
	}
	if at, want := pendingRitual(t, pool, u.ID, rituals.KindMorning), rituals.NextDaily(time.Now(), tbilisi, rituals.Clock{Hour: 7, Minute: 15}); !at.Equal(want) {
		t.Errorf("morning agenda at %v, want %v", at.In(tbilisi), want.In(tbilisi))
	}
	if _, ok := pendingRitualOK(t, pool, u.ID, rituals.KindEvening); ok {
		t.Error("a disabled evening agenda is still scheduled")
	}
	if w.n != 1 {
		t.Errorf("scheduler woken %d times, want 1", w.n)
	}

	if _, err := s.ChangeRituals(t.Context(), u.ID, func(r *rituals.Schedule) { r.DailyOn = true }); err != nil {
		t.Fatal(err)
	}
	if at, want := pendingRitual(t, pool, u.ID, rituals.KindDaily), rituals.NextDaily(time.Now(), tbilisi, rituals.Clock{Hour: 21}); !at.Equal(want) {
		t.Errorf("re-enabled daily review at %v, want %v", at.In(tbilisi), want.In(tbilisi))
	}
}
