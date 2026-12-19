//go:build integration

package google

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

// pulledItem is an item as a pull left it, with its unsent reminders.
type pulledItem struct {
	id        uuid.UUID
	list      string
	content   string
	source    string
	dueAt     time.Time
	allDay    bool
	done      bool
	calendar  string
	eventID   string
	reminders []time.Time
}

type pullFixture struct {
	t       *testing.T
	pool    *pgxpool.Pool
	store   *PGStore
	gtd     *gtd.Service
	user    identity.User
	account Account
	now     time.Time
}

func newPullFixture(t *testing.T) *pullFixture {
	t.Helper()
	pool := postgrestest.Open(t)
	ctx := t.Context()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, rand.Int64(), i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	f := &pullFixture{
		t: t, pool: pool, store: NewPGStore(pool), gtd: gtd.NewService(pool, noWake{}), user: u,
		now: time.Now().Truncate(time.Second),
	}
	if saved, err := f.store.SaveAccount(ctx, u.ID, []byte("sealed"), "belka-cal"); err != nil || !saved {
		t.Fatalf("SaveAccount = %v, %v", saved, err)
	}
	if f.account, err = f.store.Account(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *pullFixture) batch(calendar string, fetchedAt time.Time, events ...RemoteEvent) PullBatch {
	return PullBatch{
		UserID: f.user.ID, AccountID: f.account.ID, Calendar: calendar, Events: events,
		From: f.now.Add(-pullBehind), To: f.now.Add(pullAhead), FetchedAt: fetchedAt,
	}
}

func (f *pullFixture) apply(b PullBatch) bool {
	f.t.Helper()
	changed, err := f.store.ApplyPull(f.t.Context(), b)
	if err != nil {
		f.t.Fatal(err)
	}
	return changed
}

// clarified is a Belka calendar item that Google has: clarified, pushed and finished.
func (f *pullFixture) clarified(content string, due time.Time) pulledItem {
	f.t.Helper()
	ctx := f.t.Context()
	id, err := f.gtd.CaptureText(ctx, f.user.ID, content)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.gtd.Clarify(ctx, f.user.ID, id, gtd.Calendar{DueAt: due}); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx,
		`UPDATE items SET google_push_at = NULL, google_synced_at = now() - interval '1 minute' WHERE id = $1`, id,
	); err != nil {
		f.t.Fatal(err)
	}
	return f.item(id)
}

func (f *pullFixture) item(id uuid.UUID) pulledItem {
	f.t.Helper()
	it, ok := f.find(`i.id = $1`, id)
	if !ok {
		f.t.Fatalf("item %s is gone", id)
	}
	return it
}

// byEvent finds the user's item of a Google event; ok is false if there is none.
func (f *pullFixture) byEvent(calendar, eventID string) (pulledItem, bool) {
	f.t.Helper()
	return f.find(`i.user_id = $1 AND i.google_calendar = $2 AND i.google_event_id = $3`, f.user.ID, calendar, eventID)
}

func (f *pullFixture) find(where string, args ...any) (pulledItem, bool) {
	f.t.Helper()
	var (
		it                pulledItem
		calendar, eventID *string
	)
	err := f.pool.QueryRow(f.t.Context(), `
		SELECT i.id, i.list, i.content, i.source, i.due_at, i.due_all_day, i.completed_at IS NOT NULL,
		       i.google_calendar, i.google_event_id,
		       coalesce(array_agg(r.fire_at ORDER BY r.fire_at) FILTER (WHERE r.id IS NOT NULL), '{}')
		FROM items i LEFT JOIN reminders r ON r.item_id = i.id AND r.sent_at IS NULL
		WHERE `+where+`
		GROUP BY i.id`, args...,
	).Scan(&it.id, &it.list, &it.content, &it.source, &it.dueAt, &it.allDay, &it.done, &calendar, &eventID, &it.reminders)
	if errors.Is(err, pgx.ErrNoRows) {
		return pulledItem{}, false
	}
	if err != nil {
		f.t.Fatal(err)
	}
	if calendar != nil {
		it.calendar, it.eventID = *calendar, *eventID
	}
	return it, true
}

func TestClaimPull(t *testing.T) {
	f := newPullFixture(t)
	ctx := t.Context()
	// Other tests' accounts may be due too: claim until ours comes.
	var j PullJob
	for {
		var err error
		j, err = f.store.ClaimPull(ctx)
		if err != nil {
			t.Fatalf("ClaimPull err = %v before our account was claimed", err)
		}
		if j.AccountID == f.account.ID {
			break
		}
	}
	if j.Owner.UserID != f.user.ID || j.Owner.Locale != i18n.EN || j.Owner.Timezone != f.user.Timezone ||
		j.CalendarID != "belka-cal" || string(j.SealedToken) != "sealed" || j.Owner.TelegramID == 0 {
		t.Fatalf("job = %+v", j)
	}
	var nextIn time.Duration
	if err := f.pool.QueryRow(ctx,
		`SELECT extract(epoch FROM pull_at - now())::int * interval '1 second' FROM google_accounts WHERE id = $1`, f.account.ID,
	).Scan(&nextIn); err != nil {
		t.Fatal(err)
	}
	if nextIn < pullInterval-5*time.Second || nextIn > pullInterval {
		t.Fatalf("next pull in %v, want %v", nextIn, pullInterval)
	}
	for {
		j, err := f.store.ClaimPull(ctx)
		if errors.Is(err, ErrNoPullJob) {
			break
		}
		if err != nil || j.AccountID == f.account.ID {
			t.Fatalf("second claim = %+v, %v; the account is not due again yet", j, err)
		}
	}
}

// A manual pull claims the user's account whether it is due or not.
func TestClaimUserPull(t *testing.T) {
	f := newPullFixture(t)
	ctx := t.Context()
	for range 2 { // the second time the account is not due
		j, err := f.store.ClaimUserPull(ctx, f.user.ID)
		if err != nil || j.AccountID != f.account.ID || j.Owner.UserID != f.user.ID || j.CalendarID != "belka-cal" {
			t.Fatalf("ClaimUserPull = %+v, %v", j, err)
		}
	}
	if _, err := f.store.ClaimUserPull(ctx, uuid.New()); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("ClaimUserPull of a user without a connection = %v, want ErrNotConnected", err)
	}
}

func TestApplyPullBelkaCalendar(t *testing.T) {
	f := newPullFixture(t)
	ctx := t.Context()
	tomorrow := f.now.Add(24 * time.Hour)

	edited := f.clarified("dentist", tomorrow)
	deleted := f.clarified("call the bank", tomorrow)
	done := f.clarified("gym", tomorrow)
	if err := f.gtd.Complete(ctx, f.user.ID, done.id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE items SET google_push_at = NULL WHERE id = $1`, done.id); err != nil {
		t.Fatal(err)
	}
	later := f.clarified("passport", f.now.AddDate(0, 2, 0)) // outside the window
	pending := f.clarified("haircut", tomorrow)
	if _, err := f.pool.Exec(ctx, `UPDATE items SET google_push_at = now() WHERE id = $1`, pending.id); err != nil {
		t.Fatal(err)
	}

	moved := tomorrow.Add(3 * time.Hour)
	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	b := f.batch(calendarBelka, f.now,
		RemoteEvent{ID: edited.eventID, Summary: "dentist (Dr. Beridze)", Start: moved},
		RemoteEvent{ID: done.eventID, Summary: "✓ gym", Start: moved},
		RemoteEvent{ID: "made_in_google", Summary: "trip", Start: day, AllDay: true},
	)

	missing, err := f.store.MissingEvents(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(missing, ",") != deleted.eventID {
		t.Fatalf("missing = %v, want only the deleted item's event (not the pending or later one)", missing)
	}
	if !f.apply(b) {
		t.Fatal("ApplyPull reported no change")
	}

	if it := f.item(edited.id); it.content != "dentist (Dr. Beridze)" || !it.dueAt.Equal(moved) ||
		len(it.reminders) != 1 || !it.reminders[0].Equal(moved) {
		t.Fatalf("edited item = %+v, want the new title and time with its reminder moved", it)
	}
	if it := f.item(deleted.id); it.list != "trash" || len(it.reminders) != 0 {
		t.Fatalf("deleted item = %+v, want it in the trash without reminders", it)
	}
	if it := f.item(done.id); it.content != "gym" || !it.dueAt.Equal(tomorrow) {
		t.Fatalf("completed item = %+v, want it untouched", it)
	}
	if it := f.item(later.id); it.list != "calendar" {
		t.Fatalf("item outside the window = %+v, want it untouched", it)
	}
	if it := f.item(pending.id); it.list != "calendar" || it.content != "haircut" {
		t.Fatalf("item waiting for a push = %+v, want it untouched", it)
	}
	created, ok := f.byEvent(calendarBelka, "made_in_google")
	if !ok || created.list != "calendar" || created.source != "google" || created.content != "trip" ||
		!created.allDay || !created.dueAt.Equal(day) || len(created.reminders) != 1 {
		t.Fatalf("item of the new event = %+v, %v", created, ok)
	}

	// The same listing again changes nothing.
	b.FetchedAt = time.Now()
	b.Events = b.Events[:0:0]
	b.Events = append(b.Events,
		RemoteEvent{ID: edited.eventID, Summary: "dentist (Dr. Beridze)", Start: moved},
		RemoteEvent{ID: "made_in_google", Summary: "trip", Start: day, AllDay: true})
	if f.apply(b) {
		t.Fatal("an unchanged listing reported a change")
	}
	if n := f.count(`list = 'calendar' AND source = 'google'`); n != 1 {
		t.Fatalf("%d items from Google, want the one: no duplicates", n)
	}

	// A completed event made in Google is marked done under its own ID.
	if err := f.gtd.Complete(ctx, f.user.ID, created.id); err != nil {
		t.Fatal(err)
	}
	var pushedID string
	if err := f.pool.QueryRow(ctx, `SELECT google_event_id FROM items WHERE id = $1`, created.id).Scan(&pushedID); err != nil {
		t.Fatal(err)
	}
	if pushedID != "made_in_google" {
		t.Fatalf("event ID = %q", pushedID)
	}
}

// An event's call link, place and description follow it; a change of only those keeps
// the reminder as it is.
func TestApplyPullEventDetails(t *testing.T) {
	f := newPullFixture(t)
	ctx := t.Context()
	start := f.now.Add(24 * time.Hour)
	event := RemoteEvent{
		ID: "standup", Summary: "standup", Start: start,
		MeetingURL: "https://zoom.us/j/1", Location: "Room 4", Description: "Agenda",
	}
	f.apply(f.batch(calendarPrimary, f.now, event))
	it, ok := f.byEvent(calendarPrimary, "standup")
	if !ok {
		t.Fatal("the event made no item")
	}
	details := func() (meeting, location, description *string, reminder uuid.UUID) {
		t.Helper()
		if err := f.pool.QueryRow(ctx, `
			SELECT i.google_meeting_url, i.google_location, i.google_description, r.id
			FROM items i JOIN reminders r ON r.item_id = i.id AND r.sent_at IS NULL
			WHERE i.id = $1`, it.id,
		).Scan(&meeting, &location, &description, &reminder); err != nil {
			t.Fatal(err)
		}
		return
	}
	meeting, location, description, reminder := details()
	if *meeting != event.MeetingURL || *location != "Room 4" || *description != "Agenda" {
		t.Fatalf("details = %q, %q, %q", *meeting, *location, *description)
	}

	event.MeetingURL, event.Location, event.Description = "https://meet.google.com/abc", "", ""
	if !f.apply(f.batch(calendarPrimary, time.Now(), event)) {
		t.Fatal("changed details reported no change")
	}
	meeting, location, description, kept := details()
	if *meeting != event.MeetingURL || location != nil || description != nil {
		t.Fatalf("details = %v, %v, %v; want the new link and no place or description", *meeting, location, description)
	}
	if kept != reminder {
		t.Fatal("a change of the details only replaced the reminder")
	}
}

// A manual pull during the background one: both see a new event, one item is made.
func TestConcurrentPullsMakeOneItem(t *testing.T) {
	f := newPullFixture(t)
	for i := range 20 {
		b := f.batch(calendarPrimary, f.now, RemoteEvent{ID: fmt.Sprintf("new-%d", i), Summary: "standup", Start: f.now.Add(time.Hour)})
		errs := make(chan error, 2)
		for range 2 {
			go func() {
				_, err := f.store.ApplyPull(context.Background(), b)
				errs <- err
			}()
		}
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatalf("pull %d: %v", i, err)
			}
		}
	}
	if n := f.count(`source = 'google'`); n != 20 {
		t.Fatalf("%d items, want one per event", n)
	}
}

// A push that ends after the listing started is newer than what the pull read.
func TestApplyPullSkipsItemsPushedMeanwhile(t *testing.T) {
	f := newPullFixture(t)
	it := f.clarified("dentist", f.now.Add(24*time.Hour))
	if _, err := f.pool.Exec(t.Context(), `UPDATE items SET google_synced_at = now() WHERE id = $1`, it.id); err != nil {
		t.Fatal(err)
	}
	listed := f.now.Add(-time.Minute) // before the push ended: the event was not there yet

	if f.apply(f.batch(calendarBelka, listed)) {
		t.Fatal("ApplyPull changed an item pushed after the listing")
	}
	if got := f.item(it.id); got.list != "calendar" {
		t.Fatalf("item = %+v, want it kept", got)
	}
}

func TestApplyPullPrimaryCalendar(t *testing.T) {
	f := newPullFixture(t)
	ctx := t.Context()
	soon := f.now.Add(2 * time.Hour)
	past := f.now.Add(-2 * time.Hour)

	f.apply(f.batch(calendarPrimary, f.now,
		RemoteEvent{ID: "standup", Summary: "standup", Start: soon},
		RemoteEvent{ID: "earlier", Summary: "breakfast", Start: past},
		RemoteEvent{ID: "cancelled-later", Summary: "1:1", Start: soon},
	))
	standup, ok := f.byEvent(calendarPrimary, "standup")
	if !ok || standup.list != "calendar" || standup.source != "google" || len(standup.reminders) != 1 || !standup.reminders[0].Equal(soon) {
		t.Fatalf("standup = %+v, %v", standup, ok)
	}
	if earlier, _ := f.byEvent(calendarPrimary, "earlier"); len(earlier.reminders) != 0 {
		t.Fatalf("a past event got a reminder: %+v", earlier)
	}

	// Read-only: shown as such, cannot be completed.
	entries, _, err := f.gtd.ListPage(ctx, f.user.ID, gtd.ListCalendar, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.ReadOnly {
			t.Fatalf("entry %+v is not read-only", e)
		}
	}
	if err := f.gtd.Complete(ctx, f.user.ID, standup.id); !errors.Is(err, gtd.ErrNotOpen) {
		t.Fatalf("Complete of a main calendar event err = %v, want ErrNotOpen", err)
	}

	// A day later: «earlier» is before the window and «cancelled-later» was cancelled.
	b := f.batch(calendarPrimary, time.Now(), RemoteEvent{ID: "standup", Summary: "standup", Start: soon})
	b.From = soon.Add(-time.Hour)
	if !f.apply(b) {
		t.Fatal("ApplyPull reported no change")
	}
	for _, id := range []string{"earlier", "cancelled-later"} {
		if it, ok := f.byEvent(calendarPrimary, id); ok {
			t.Fatalf("copy of %s = %+v, want it deleted", id, it)
		}
	}
	if _, ok := f.byEvent(calendarPrimary, "standup"); !ok {
		t.Fatal("the remaining event's copy is gone")
	}
	var pushDue bool
	if err := f.pool.QueryRow(ctx, `SELECT google_push_at IS NOT NULL FROM items WHERE id = $1`, standup.id).Scan(&pushDue); err != nil {
		t.Fatal(err)
	}
	if pushDue {
		t.Fatal("a main calendar event is due for a push to «Belka»")
	}
}

func TestDisconnectAfterPull(t *testing.T) {
	f := newPullFixture(t)
	ctx := t.Context()
	soon := f.now.Add(2 * time.Hour)
	f.apply(f.batch(calendarPrimary, f.now, RemoteEvent{ID: "standup", Summary: "standup", Start: soon}))
	f.apply(f.batch(calendarBelka, f.now, RemoteEvent{ID: "made_in_google", Summary: "trip", Start: soon}))
	trip, _ := f.byEvent(calendarBelka, "made_in_google")

	if deleted, err := f.store.DeleteAccount(ctx, f.user.ID, f.account.ID); err != nil || !deleted {
		t.Fatalf("DeleteAccount = %v, %v", deleted, err)
	}

	if _, ok := f.byEvent(calendarPrimary, "standup"); ok {
		t.Fatal("a copy of the main calendar outlived the connection")
	}
	it := f.item(trip.id)
	if it.list != "calendar" || it.eventID != strings.ReplaceAll(trip.id.String(), "-", "") {
		t.Fatalf("item made in Google = %+v, want it kept under its own event ID for the next calendar", it)
	}

	// A pull that read Google before the disconnect brings nothing back.
	if f.apply(f.batch(calendarPrimary, f.now, RemoteEvent{ID: "standup", Summary: "standup", Start: soon})) {
		t.Fatal("a pull of a disconnected account changed items")
	}
	if _, ok := f.byEvent(calendarPrimary, "standup"); ok {
		t.Fatal("a pull of a disconnected account brought a copy back")
	}
}

func (f *pullFixture) count(where string) int {
	f.t.Helper()
	var n int
	if err := f.pool.QueryRow(f.t.Context(),
		`SELECT count(*) FROM items WHERE user_id = $1 AND `+where, f.user.ID).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// A monthly item moved in Google repeats on its new day of the month.
func TestApplyPullMovesTheMonthlyDay(t *testing.T) {
	f := newPullFixture(t)
	ctx := t.Context()
	it := f.clarified("pay the rent", f.now.Add(24*time.Hour))
	if err := f.gtd.SetRecurrence(ctx, f.user.ID, it.id, "monthly"); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(f.user.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	moved := it.dueAt.Add(5 * 24 * time.Hour)
	f.apply(f.batch(calendarBelka, time.Now(), RemoteEvent{ID: it.eventID, Summary: "pay the rent", Start: moved}))

	var day int
	if err := f.pool.QueryRow(ctx, `SELECT recurrence_day FROM items WHERE id = $1`, it.id).Scan(&day); err != nil {
		t.Fatal(err)
	}
	if want := moved.In(loc).Day(); day != want {
		t.Fatalf("recurrence day = %d, want %d (the day it was moved to)", day, want)
	}
}

// A short month clamps the occurrence's date, not the series' day.
func TestApplyPullKeepsTheMonthlyDayOnSameLocalDate(t *testing.T) {
	for _, tc := range []struct {
		name        string
		shift       time.Duration
		description string
	}{
		{name: "description edit", description: "Updated in Google"},
		{name: "time edit", shift: 2 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPullFixture(t)
			ctx := t.Context()
			loc, err := time.LoadLocation(f.user.Timezone)
			if err != nil {
				t.Fatal(err)
			}
			it := f.clarified("pay the rent", time.Date(2027, time.February, 28, 9, 0, 0, 0, loc))
			if _, err := f.pool.Exec(ctx,
				`UPDATE items SET recurrence = 'monthly', recurrence_day = 31 WHERE id = $1`, it.id,
			); err != nil {
				t.Fatal(err)
			}

			if !f.apply(f.batch(calendarBelka, time.Now(), RemoteEvent{
				ID: it.eventID, Summary: it.content, Start: it.dueAt.Add(tc.shift), Description: tc.description,
			})) {
				t.Fatal("pull did not apply the edit")
			}

			var day int
			if err := f.pool.QueryRow(ctx, `SELECT recurrence_day FROM items WHERE id = $1`, it.id).Scan(&day); err != nil {
				t.Fatal(err)
			}
			if day != 31 {
				t.Fatalf("recurrence day = %d, want 31", day)
			}
		})
	}
}
