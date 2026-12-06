//go:build integration

package scheduler

import (
	"context"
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

type noWake struct{}

func (noWake) Wake() {}

// calendarItem registers a user and puts an item due at due into their calendar,
// which schedules its reminder.
func calendarItem(t *testing.T, pool *pgxpool.Pool, due time.Time) (telegramID int64, itemID uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	telegramID = rand.Int64()
	u, err := identity.NewService(pool).RegisterTelegram(ctx, telegramID, i18n.RU)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	g := gtd.NewService(pool, noWake{})
	itemID, err = g.CaptureText(ctx, u.ID, "dentist")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Clarify(ctx, u.ID, itemID, gtd.Calendar{DueAt: due}); err != nil {
		t.Fatal(err)
	}
	return telegramID, itemID
}

// dueFor returns the due reminder of item, if any. The test database is shared
// with other tests, so other users' reminders may be due as well.
func dueFor(t *testing.T, s *PGStore, itemID uuid.UUID) (Reminder, bool) {
	t.Helper()
	due, err := s.Due(t.Context(), time.Now(), 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range due {
		if r.ItemID == itemID {
			return r, true
		}
	}
	return Reminder{}, false
}

func TestPGStoreDueAndMarkSent(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewPGStore(pool)
	dueAt := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
	telegramID, itemID := calendarItem(t, pool, dueAt)
	_, future := calendarItem(t, pool, time.Now().Add(time.Hour))

	r, ok := dueFor(t, s, itemID)
	if !ok {
		t.Fatal("the due reminder is not returned")
	}
	if r.TelegramID != telegramID || r.Locale != i18n.RU || r.Timezone != "Asia/Tbilisi" ||
		r.ItemContent != "dentist" || !r.DueAt.Equal(dueAt) || r.DueAllDay {
		t.Fatalf("reminder = %+v", r)
	}
	if _, ok := dueFor(t, s, future); ok {
		t.Fatal("a future reminder is returned as due")
	}
	if _, ok, err := s.NextFireAt(t.Context()); err != nil || !ok {
		t.Fatalf("NextFireAt = %v, %v; want a pending reminder", ok, err)
	}

	if err := s.MarkSent(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := dueFor(t, s, itemID); ok {
		t.Fatal("a sent reminder is returned again")
	}
}

func TestPGStorePostpone(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewPGStore(pool)
	_, itemID := calendarItem(t, pool, time.Now().Add(-time.Minute))
	r, _ := dueFor(t, s, itemID)

	if err := s.Postpone(t.Context(), r.ID, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, ok := dueFor(t, s, itemID); ok {
		t.Fatal("a postponed reminder is still due")
	}
}

func TestPGStoreMarkBlockedSkipsTheUser(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewPGStore(pool)
	_, itemID := calendarItem(t, pool, time.Now().Add(-time.Minute))
	r, _ := dueFor(t, s, itemID)

	if err := s.MarkBlocked(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	var blocked bool
	if err := pool.QueryRow(t.Context(), `
		SELECT u.bot_blocked_at IS NOT NULL FROM users u JOIN reminders r ON r.user_id = u.id
		WHERE r.id = $1 AND r.sent_at IS NOT NULL`, r.ID,
	).Scan(&blocked); err != nil || !blocked {
		t.Fatalf("after MarkBlocked: user blocked = %v, %v; want the reminder sent and the user blocked", blocked, err)
	}

	// Another due reminder of the same user is skipped: the user cannot receive it.
	if _, err := pool.Exec(t.Context(),
		`UPDATE reminders SET sent_at = NULL, fire_at = now() - interval '1 minute' WHERE id = $1`, r.ID,
	); err != nil {
		t.Fatal(err)
	}
	if _, ok := dueFor(t, s, itemID); ok {
		t.Fatal("a reminder of a user who blocked the bot is due")
	}
}
