//go:build integration

package google

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

type noWake struct{}

func (noWake) Wake() {}

func TestPGStore(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	telegramID := rand.Int64()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, telegramID, i18n.RU)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	s := NewPGStore(pool)
	now := time.Now()

	if err := s.SaveState(ctx, "fresh", u.ID, now.Add(stateTTL)); err != nil {
		t.Fatal(err)
	}
	owner, err := s.TakeState(ctx, "fresh", now)
	if err != nil {
		t.Fatal(err)
	}
	want := Owner{UserID: u.ID, TelegramID: telegramID, Locale: i18n.RU, Timezone: u.Timezone}
	if owner != want {
		t.Fatalf("TakeState = %+v, want %+v", owner, want)
	}
	if _, err := s.TakeState(ctx, "fresh", now); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("second TakeState err = %v, want ErrStateNotFound", err)
	}

	if err := s.SaveState(ctx, "stale", u.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeState(ctx, "stale", now.Add(time.Hour)); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("TakeState of an expired state err = %v, want ErrStateNotFound", err)
	}

	// A new link replaces the user's earlier one; a cancelled link is gone.
	if err := s.SaveState(ctx, "older", u.ID, now.Add(stateTTL)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveState(ctx, "newer", u.ID, now.Add(stateTTL)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeState(ctx, "older", now); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("TakeState of a replaced state err = %v, want ErrStateNotFound", err)
	}
	if err := s.DeleteState(ctx, "newer"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeState(ctx, "newer", now); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("TakeState of a deleted state err = %v, want ErrStateNotFound", err)
	}

	if _, err := s.Account(ctx, u.ID); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Account before SaveAccount err = %v, want ErrNotConnected", err)
	}
	if saved, err := s.SaveAccount(ctx, u.ID, []byte("first"), "cal-1"); err != nil || !saved {
		t.Fatalf("SaveAccount = %v, %v; want saved", saved, err)
	}
	if saved, err := s.SaveAccount(ctx, u.ID, []byte("second"), "cal-2"); err != nil || saved { // an overlapping sign-in loses
		t.Fatalf("second SaveAccount = %v, %v; want not saved", saved, err)
	}
	a, err := s.Account(ctx, u.ID)
	if err != nil || string(a.SealedToken) != "first" || a.CalendarID != "cal-1" || a.ID == uuid.Nil {
		t.Fatalf("Account = %+v, %v; want the first one with an ID", a, err)
	}

	if _, err := s.DeleteAccount(ctx, u.ID, uuid.New()); err != nil { // another connection's ID
		t.Fatal(err)
	}
	if _, err := s.Account(ctx, u.ID); err != nil {
		t.Fatalf("DeleteAccount with a foreign ID deleted the account: %v", err)
	}
	if _, err := s.DeleteAccount(ctx, u.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Account(ctx, u.ID); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Account after DeleteAccount err = %v, want ErrNotConnected", err)
	}
}

func TestPGStorePushQueue(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	telegramID := rand.Int64()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, telegramID, i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	g := gtd.NewService(pool, noWake{})
	s := NewPGStore(pool)
	due := time.Now().Add(24 * time.Hour).Truncate(time.Second)

	itemID, err := g.CaptureText(ctx, u.ID, "dentist")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Clarify(ctx, u.ID, itemID, gtd.Calendar{DueAt: due}); err != nil {
		t.Fatal(err)
	}
	claimOurs := func() (PushJob, error) {
		t.Helper()
		j, err := s.ClaimPush(ctx)
		if err == nil && j.ItemID != itemID {
			t.Fatalf("claimed item %s of another test", j.ItemID)
		}
		return j, err
	}
	pushState := func() (pushDue bool, attempts int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `
			SELECT coalesce(google_push_at <= now(), false), google_push_attempts
			FROM items WHERE id = $1`, itemID,
		).Scan(&pushDue, &attempts); err != nil {
			t.Fatal(err)
		}
		return pushDue, attempts
	}

	if _, err := claimOurs(); !errors.Is(err, ErrNoPushJob) {
		t.Fatalf("claim without a connection err = %v, want ErrNoPushJob", err)
	}
	if saved, err := s.SaveAccount(ctx, u.ID, []byte("sealed"), "belka-cal"); err != nil || !saved {
		t.Fatalf("SaveAccount = %v, %v", saved, err)
	}
	a, err := s.Account(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}

	j, err := claimOurs()
	if err != nil {
		t.Fatal(err)
	}
	if j.UserID != u.ID || j.TelegramID != telegramID || j.Locale != i18n.EN || j.Content != "dentist" ||
		!j.DueAt.Equal(due) || j.AllDay || j.Completed || j.AccountID != a.ID ||
		j.CalendarID != "belka-cal" || string(j.SealedToken) != "sealed" || j.Timezone != u.Timezone ||
		j.EventID != strings.ReplaceAll(itemID.String(), "-", "") {
		t.Fatalf("job = %+v", j)
	}
	if _, err := claimOurs(); !errors.Is(err, ErrNoPushJob) {
		t.Fatalf("claim of a leased item err = %v, want ErrNoPushJob", err)
	}

	if err := s.RetryPush(ctx, j, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if pushDue, attempts := pushState(); !pushDue || attempts != 1 {
		t.Fatalf("after RetryPush: due %v, attempts %d", pushDue, attempts)
	}
	if j, err = claimOurs(); err != nil || j.Attempts != 1 {
		t.Fatalf("claim after a retry = %+v, %v", j, err)
	}
	if err := s.FinishPush(ctx, j); err != nil {
		t.Fatal(err)
	}
	if pushDue, attempts := pushState(); pushDue || attempts != 0 {
		t.Fatalf("after FinishPush: due %v, attempts %d", pushDue, attempts)
	}

	// Completed while its push runs: the push ends, and the item is due again.
	if _, err := pool.Exec(ctx, `UPDATE items SET google_push_at = now() WHERE id = $1`, itemID); err != nil {
		t.Fatal(err)
	}
	if j, err = claimOurs(); err != nil {
		t.Fatal(err)
	}
	if err := g.Complete(ctx, u.ID, itemID); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishPush(ctx, j); err != nil {
		t.Fatal(err)
	}
	if j, err = claimOurs(); err != nil || !j.Completed {
		t.Fatalf("claim of the completed item = %+v, %v; want completed", j, err)
	}

	// Disconnecting while the push runs: the push's end must not undo the reset.
	if deleted, err := s.DeleteAccount(ctx, u.ID, a.ID); err != nil || !deleted {
		t.Fatalf("DeleteAccount = %v, %v", deleted, err)
	}
	if err := s.FinishPush(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err := s.RetryPush(ctx, j, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var pushNull bool
	var attempts int
	if err := pool.QueryRow(ctx,
		`SELECT google_push_at IS NULL, google_push_attempts FROM items WHERE id = $1`, itemID,
	).Scan(&pushNull, &attempts); err != nil {
		t.Fatal(err)
	}
	if !pushNull || attempts != 0 { // a completed item is not pushed to the next connection
		t.Fatalf("after DeleteAccount and the old push's end: push_at NULL %v, attempts %d", pushNull, attempts)
	}

	// An open item of a lost connection goes to the next one.
	openID, err := g.CaptureText(ctx, u.ID, "call the bank")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Clarify(ctx, u.ID, openID, gtd.Calendar{DueAt: due}); err != nil {
		t.Fatal(err)
	}
	if saved, err := s.SaveAccount(ctx, u.ID, []byte("sealed"), "belka-cal"); err != nil || !saved {
		t.Fatalf("SaveAccount = %v, %v", saved, err)
	}
	a, err = s.Account(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := s.ClaimPush(ctx)
	if err != nil || stale.ItemID != openID {
		t.Fatalf("claim of the open item = %+v, %v", stale, err)
	}
	if _, err := s.DeleteAccount(ctx, u.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishPush(ctx, stale); err != nil {
		t.Fatal(err)
	}
	var openDue bool
	if err := pool.QueryRow(ctx,
		`SELECT coalesce(google_push_at <= now(), false) FROM items WHERE id = $1`, openID,
	).Scan(&openDue); err != nil {
		t.Fatal(err)
	}
	if !openDue {
		t.Fatal("an open item pushed to a disconnected calendar is not due for the next connection")
	}
	if deleted, err := s.DeleteAccount(ctx, u.ID, a.ID); err != nil || deleted {
		t.Fatalf("second DeleteAccount = %v, %v; want not deleted", deleted, err)
	}
}
