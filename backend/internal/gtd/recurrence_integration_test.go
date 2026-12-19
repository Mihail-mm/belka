//go:build integration

package gtd

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

// openCalendar returns the user's open calendar items with their recurrence, by due time.
func openCalendar(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) (ids []uuid.UUID, rules []string, due []time.Time) {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
		SELECT id, recurrence, due_at FROM items
		WHERE user_id = $1 AND list = 'calendar' AND completed_at IS NULL ORDER BY due_at`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id   uuid.UUID
			rule string
			at   time.Time
		)
		if err := rows.Scan(&id, &rule, &at); err != nil {
			t.Fatal(err)
		}
		ids, rules, due = append(ids, id), append(rules, rule), append(due, at)
	}
	return ids, rules, due
}

func TestCompletingARecurringItemMakesTheNext(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)

	dueAt := time.Now().Add(time.Hour).Truncate(time.Minute)
	photo := captureMessage(t, s, user, Message{MessageID: 7, Content: "water the plants", Media: &Media{Kind: MediaPhoto, FileID: "p1"}})
	if err := s.Clarify(ctx, user, photo, Calendar{DueAt: dueAt, Recurrence: "daily"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetText(ctx, user, photo, "water the plants", "the big ones too"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTags(ctx, user, photo, []string{"home"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetProperties(ctx, user, photo, []Property{{"area", "Home"}}); err != nil {
		t.Fatal(err)
	}

	if err := s.Complete(ctx, user, photo); err != nil {
		t.Fatal(err)
	}
	if err := s.Complete(ctx, user, photo); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("second complete: err = %v", err)
	}
	ids, rules, due := openCalendar(t, pool, user)
	if len(ids) != 1 || rules[0] != "daily" || !due[0].Equal(dueAt.AddDate(0, 0, 1)) {
		t.Fatalf("open calendar after completing = %v %v %v; want one daily item a day later", ids, rules, due)
	}
	next := ids[0]
	it, err := s.Item(ctx, user, next)
	if err != nil || it.Content != "water the plants" || it.Description != "the big ones too" {
		t.Fatalf("next = %+v, %v", it, err)
	}
	if tags, _ := s.ItemTags(ctx, user, next); !slices.Equal(tags, []string{"home"}) {
		t.Fatalf("next tags = %v", tags)
	}
	if props, _ := s.ItemProperties(ctx, user, next); !slices.Equal(props, []Property{{"area", "Home"}}) {
		t.Fatalf("next properties = %v", props)
	}
	if media, _ := s.Media(ctx, user, next); len(media) != 1 || media[0].FileID != "p1" {
		t.Fatalf("next media = %+v", media)
	}
	var reminders int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM reminders WHERE item_id = $1 AND kind = 'item_due' AND sent_at IS NULL`, next,
	).Scan(&reminders); err != nil || reminders != 1 {
		t.Fatalf("reminders of the next = %d, %v", reminders, err)
	}

	once := clarified(t, s, user, "dentist", Calendar{DueAt: dueAt})
	if err := s.Complete(ctx, user, once); err != nil {
		t.Fatal(err)
	}
	if ids, _, _ := openCalendar(t, pool, user); len(ids) != 1 {
		t.Fatalf("a one-off item repeated: %v", ids)
	}
}

func TestSetRecurrence(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user, stranger := newUser(t, pool), newUser(t, pool)
	var tz string
	if err := pool.QueryRow(ctx, `SELECT timezone FROM users WHERE id = $1`, user).Scan(&tz); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatal(err)
	}
	dueAt := time.Date(time.Now().Year()+1, 1, 31, 12, 0, 0, 0, loc)
	rent := clarified(t, s, user, "pay the rent", Calendar{DueAt: dueAt})
	recurrenceDay := func() *int {
		t.Helper()
		var day *int
		if err := pool.QueryRow(ctx, `SELECT recurrence_day FROM items WHERE id = $1`, rent).Scan(&day); err != nil {
			t.Fatal(err)
		}
		return day
	}

	if err := s.SetRecurrence(ctx, user, rent, "monthly"); err != nil {
		t.Fatal(err)
	}
	if day := recurrenceDay(); day == nil || *day != 31 {
		t.Fatalf("recurrence day = %v, want 31", day)
	}
	if err := s.SetRecurrence(ctx, user, rent, ""); err != nil {
		t.Fatal(err)
	}
	if _, rules, _ := openCalendar(t, pool, user); rules[0] != "" || recurrenceDay() != nil {
		t.Fatalf("after stopping: rule %q, day %v", rules[0], recurrenceDay())
	}
	if err := s.SetRecurrence(ctx, user, rent, "yearly"); !errors.Is(err, ErrBadRecurrence) {
		t.Fatalf("unknown rule: err = %v", err)
	}
	if err := s.SetRecurrence(ctx, stranger, rent, "daily"); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("another user's item: err = %v", err)
	}
	if err := s.SetRecurrence(ctx, user, capture(t, s, user, "not in the calendar"), "daily"); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("an inbox item: err = %v", err)
	}
	var google uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO items (id, user_id, list, content, source, due_at, google_event_id, google_calendar, google_synced_at)
		VALUES (gen_random_uuid(), $1, 'calendar', 'team sync', 'google', now(), 'evt1', 'primary', now())
		RETURNING id`, user,
	).Scan(&google); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRecurrence(ctx, user, google, "weekly"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("main calendar event: err = %v", err)
	}

	// Leaving the calendar stops the repeating.
	if err := s.SetRecurrence(ctx, user, rent, "weekly"); err != nil {
		t.Fatal(err)
	}
	if err := s.Move(ctx, user, rent, Someday{}); err != nil {
		t.Fatal(err)
	}
	var rule string
	if err := pool.QueryRow(ctx, `SELECT recurrence FROM items WHERE id = $1`, rent).Scan(&rule); err != nil || rule != "" {
		t.Fatalf("recurrence after leaving the calendar = %q, %v", rule, err)
	}
}
