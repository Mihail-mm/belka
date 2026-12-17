//go:build integration

package scheduler

import (
	"context"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

type noWake struct{}

func (noWake) Wake() {}

// calendarItem registers a user and puts an item due at due into their calendar,
// which schedules its reminder.
func calendarItem(t *testing.T, pool *pgxpool.Pool, due time.Time) (telegramID int64, itemID uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	telegramID = rand.Int64()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, telegramID, i18n.RU)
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

func TestPGStoreDueCarriesItemMediaAndEvent(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, rand.Int64(), i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	g := gtd.NewService(pool, noWake{})
	video := gtd.Media{Kind: gtd.MediaVideo, FileID: "clip"}
	photo := gtd.Media{Kind: gtd.MediaPhoto, FileID: "pic"}
	itemID, _, err := g.CaptureMessage(ctx, u.ID, gtd.Message{Content: "dance", Media: &video, MessageID: 2, MediaGroupID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.CaptureMessage(ctx, u.ID, gtd.Message{Media: &photo, MessageID: 1, MediaGroupID: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := g.Clarify(ctx, u.ID, itemID, gtd.Calendar{DueAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`UPDATE items SET google_meeting_url = 'https://zoom.us/j/1', google_location = 'Studio' WHERE id = $1`, itemID,
	); err != nil {
		t.Fatal(err)
	}

	r, ok := dueFor(t, NewPGStore(pool), itemID)
	if !ok {
		t.Fatal("the due reminder is not returned")
	}
	if len(r.Media) != 2 || r.Media[0] != photo || r.Media[1] != video {
		t.Fatalf("media = %+v, want in message order", r.Media)
	}
	if r.MeetingURL != "https://zoom.us/j/1" || r.Location != "Studio" {
		t.Fatalf("event details = %q, %q", r.MeetingURL, r.Location)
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

// dueRituals returns the user's due ritual reminders by kind.
func dueRituals(t *testing.T, s *PGStore, telegramID int64) map[string]Reminder {
	t.Helper()
	due, err := s.Due(t.Context(), time.Now(), 1000)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Reminder{}
	for _, r := range due {
		if r.TelegramID == telegramID && r.Kind != KindItemDue {
			got[r.Kind] = r
		}
	}
	return got
}

func pendingRitual(t *testing.T, pool *pgxpool.Pool, telegramID int64, kind string) time.Time {
	t.Helper()
	var at time.Time
	if err := pool.QueryRow(t.Context(), `
		SELECT r.fire_at FROM reminders r
		JOIN user_identities ui ON ui.user_id = r.user_id AND ui.provider = 'telegram'
		WHERE ui.external_id = $1 AND r.kind = $2 AND r.sent_at IS NULL`, strconv.FormatInt(telegramID, 10), kind,
	).Scan(&at); err != nil {
		t.Fatalf("pending %s: %v", kind, err)
	}
	return at
}

// Both rituals due at once are both delivered: sending one schedules its own next
// occurrence and leaves the other pending.
// An agenda is delivered and, once sent, scheduled for the next day like the other rituals.
func TestPGStoreAgendasAreRescheduledWhenSent(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewPGStore(pool)
	telegramID, _ := calendarItem(t, pool, time.Now().Add(time.Hour))
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	if _, err := pool.Exec(t.Context(), `
		UPDATE reminders r SET fire_at = now() - interval '1 minute'
		FROM user_identities ui
		WHERE ui.user_id = r.user_id AND ui.provider = 'telegram' AND ui.external_id = $1
		  AND r.kind IN ('morning_agenda', 'evening_agenda')`, strconv.FormatInt(telegramID, 10),
	); err != nil {
		t.Fatal(err)
	}

	due := dueRituals(t, s, telegramID)
	if len(due) != 2 || due[rituals.KindMorning].TelegramID != telegramID {
		t.Fatalf("due rituals = %+v, want both agendas", due)
	}
	for kind, at := range map[string]rituals.Clock{rituals.KindMorning: {Hour: 8}, rituals.KindEvening: {Hour: 21}} {
		if err := s.MarkSent(t.Context(), due[kind].ID); err != nil {
			t.Fatal(err)
		}
		if got, want := pendingRitual(t, pool, telegramID, kind), rituals.NextDaily(time.Now(), tbilisi, at); !got.Equal(want) {
			t.Errorf("next %s = %v, want %v", kind, got.In(tbilisi), want.In(tbilisi))
		}
	}
}

func TestPGStoreRitualsAreRescheduledWhenSent(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewPGStore(pool)
	telegramID, _ := calendarItem(t, pool, time.Now().Add(time.Hour)) // the calendar item is not in the Inbox
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	if _, err := pool.Exec(t.Context(), `
		UPDATE reminders r SET fire_at = now() - interval '1 minute'
		FROM user_identities ui
		WHERE ui.user_id = r.user_id AND ui.provider = 'telegram' AND ui.external_id = $1
		  AND r.kind IN ('daily_review', 'weekly_review')`, strconv.FormatInt(telegramID, 10),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO items (id, user_id, list, content, source)
		SELECT gen_random_uuid(), user_id, 'inbox', 'x', 'text' FROM user_identities
		WHERE provider = 'telegram' AND external_id = $1`, strconv.FormatInt(telegramID, 10),
	); err != nil {
		t.Fatal(err)
	}

	due := dueRituals(t, s, telegramID)
	daily, weekly := due[rituals.KindDaily], due[rituals.KindWeekly]
	if len(due) != 2 {
		t.Fatalf("due rituals = %+v, want daily and weekly", due)
	}
	if daily.InboxCount != 1 || daily.Locale != i18n.RU || daily.Timezone != "Asia/Tbilisi" || daily.ItemID != uuid.Nil {
		t.Fatalf("daily reminder = %+v, want 1 item in the Inbox", daily)
	}

	if err := s.MarkSent(t.Context(), daily.ID); err != nil {
		t.Fatal(err)
	}
	sentAt := time.Now()
	if got, want := pendingRitual(t, pool, telegramID, rituals.KindDaily), rituals.NextDaily(sentAt, tbilisi, rituals.Clock{Hour: 21}); !got.Equal(want) {
		t.Errorf("next daily = %v, want %v", got.In(tbilisi), want.In(tbilisi))
	}
	if _, ok := dueRituals(t, s, telegramID)[rituals.KindWeekly]; !ok {
		t.Fatal("sending the daily review dropped the due weekly review")
	}

	if err := s.MarkSent(t.Context(), weekly.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := pendingRitual(t, pool, telegramID, rituals.KindWeekly), rituals.NextWeekly(time.Now(), tbilisi, time.Sunday, rituals.Clock{Hour: 18}); !got.Equal(want) {
		t.Errorf("next weekly = %v, want %v", got.In(tbilisi), want.In(tbilisi))
	}
	if left := dueRituals(t, s, telegramID); len(left) != 0 {
		t.Fatalf("still due after sending: %+v", left)
	}

	// A reminder replaced meanwhile (the user changed the time) is already gone.
	if err := s.MarkSent(t.Context(), daily.ID); err != nil {
		t.Fatalf("MarkSent of a sent ritual: %v", err)
	}
}

func TestPGStoreWaitingFollowup(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewPGStore(pool)
	ctx := t.Context()
	telegramID := rand.Int64()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, telegramID, i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	yesterday := time.Now().In(tbilisi).AddDate(0, 0, -1)
	expected := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, tbilisi) // its 09:00 has passed
	g := gtd.NewService(pool, noWake{})
	itemID, err := g.CaptureText(ctx, u.ID, "report")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Clarify(ctx, u.ID, itemID, gtd.Waiting{For: "Nino", ExpectedAt: expected}); err != nil {
		t.Fatal(err)
	}

	r, ok := dueFor(t, s, itemID)
	if !ok {
		t.Fatal("the follow-up is not returned")
	}
	if r.Kind != KindWaitingFollowup || r.TelegramID != telegramID || r.ItemContent != "report" ||
		r.WaitingFor != "Nino" || !r.WaitingExpectedAt.Equal(expected) || !r.DueAt.IsZero() {
		t.Fatalf("follow-up = %+v", r)
	}
}
