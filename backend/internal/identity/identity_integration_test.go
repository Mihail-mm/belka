//go:build integration

package identity

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

type wakes struct{ n int }

func (w *wakes) Wake() { w.n++ }

// pendingRituals returns the fire times of the user's pending ritual reminders by kind.
func pendingRituals(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) map[string]time.Time {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
		SELECT kind, fire_at FROM reminders
		WHERE user_id = $1 AND item_id IS NULL AND sent_at IS NULL`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]time.Time{}
	for rows.Next() {
		var (
			kind string
			at   time.Time
		)
		if err := rows.Scan(&kind, &at); err != nil {
			t.Fatal(err)
		}
		got[kind] = at
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

// wantDefaultRituals checks the pending rituals of a user in Asia/Tbilisi with default settings.
func wantDefaultRituals(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, scheduledAt time.Time) {
	t.Helper()
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	got := pendingRituals(t, pool, userID)
	want := map[string]time.Time{
		rituals.KindDaily:   rituals.NextDaily(scheduledAt, tbilisi, rituals.Clock{Hour: 21}),
		rituals.KindWeekly:  rituals.NextWeekly(scheduledAt, tbilisi, time.Sunday, rituals.Clock{Hour: 18}),
		rituals.KindMorning: rituals.NextDaily(scheduledAt, tbilisi, rituals.Clock{Hour: 8}),
		rituals.KindEvening: rituals.NextDaily(scheduledAt, tbilisi, rituals.Clock{Hour: 21}),
	}
	if len(got) != len(want) {
		t.Fatalf("pending rituals = %v, want %v", got, want)
	}
	for kind, at := range want {
		if !got[kind].Equal(at) {
			t.Errorf("%s at %v, want %v", kind, got[kind].In(tbilisi), at.In(tbilisi))
		}
	}
}

func TestRegisterTelegram(t *testing.T) {
	pool := postgrestest.Open(t)
	w := &wakes{}
	s := NewService(pool, w)
	ctx := t.Context()
	tgID := rand.Int64() // unique per run; the test database is shared between tests

	u, err := s.RegisterTelegram(ctx, tgID, i18n.RU)
	if err != nil {
		t.Fatal(err)
	}
	registeredAt := time.Now()
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })

	if u.Timezone != "Asia/Tbilisi" {
		t.Errorf("timezone = %q, want Asia/Tbilisi", u.Timezone)
	}

	found, err := s.FindByTelegramID(ctx, tgID)
	if err != nil {
		t.Fatal(err)
	}
	if found != u {
		t.Errorf("FindByTelegramID = %+v, want %+v", found, u)
	}

	var contexts []string
	rows, err := pool.Query(ctx, `SELECT name FROM contexts WHERE user_id = $1 ORDER BY position`, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		contexts = append(contexts, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(contexts) != len(i18n.DefaultContexts) || contexts[0] != i18n.T(i18n.RU, i18n.ContextHome) {
		t.Errorf("contexts = %v, want default contexts in ru", contexts)
	}

	var settings int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_settings WHERE user_id = $1`, u.ID).Scan(&settings); err != nil {
		t.Fatal(err)
	}
	if settings != 1 {
		t.Errorf("user_settings rows = %d, want 1", settings)
	}

	wantDefaultRituals(t, pool, u.ID, registeredAt)
	if w.n != 1 {
		t.Errorf("scheduler woken %d times, want 1", w.n)
	}

	if _, err := s.RegisterTelegram(ctx, tgID, i18n.EN); !errors.Is(err, ErrAlreadyRegistered) {
		t.Fatalf("second RegisterTelegram: got %v, want ErrAlreadyRegistered", err)
	}
}

func TestFindByTelegramIDNotFound(t *testing.T) {
	s := NewService(postgrestest.Open(t), &wakes{})
	if _, err := s.FindByTelegramID(t.Context(), rand.Int64()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

// A user who blocked the bot lost their rituals (the scheduler marks them sent without
// a next occurrence); unblocking schedules them again.
func TestUnblockSchedulesRituals(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	u, err := NewService(pool, &wakes{}).RegisterTelegram(ctx, rand.Int64(), i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	if _, err := pool.Exec(ctx, `UPDATE users SET bot_blocked_at = now() WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE reminders SET sent_at = now() WHERE user_id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}

	w := &wakes{}
	s := NewService(pool, w)
	if err := s.Unblock(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	unblockedAt := time.Now()

	var blocked bool
	if err := pool.QueryRow(ctx, `SELECT bot_blocked_at IS NOT NULL FROM users WHERE id = $1`, u.ID).Scan(&blocked); err != nil || blocked {
		t.Fatalf("blocked = %v, %v; want unblocked", blocked, err)
	}
	wantDefaultRituals(t, pool, u.ID, unblockedAt)
	if w.n != 1 {
		t.Errorf("scheduler woken %d times, want 1", w.n)
	}

	// Unblocking a user who has not blocked the bot changes nothing.
	if err := s.Unblock(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if w.n != 1 {
		t.Errorf("unblocking an unblocked user woke the scheduler")
	}
}
