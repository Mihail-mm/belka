//go:build integration

package google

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

// pushedCalendarItem registers a connected user with a calendar item already in Google.
func pushedCalendarItem(t *testing.T, pool *pgxpool.Pool, s *PGStore, g *gtd.Service) (userID, itemID uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, rand.Int64(), i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	if saved, err := s.SaveAccount(ctx, u.ID, []byte("sealed"), "belka-cal"); err != nil || !saved {
		t.Fatalf("SaveAccount = %v, %v", saved, err)
	}
	itemID, err = g.CaptureText(ctx, u.ID, "dentist")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Clarify(ctx, u.ID, itemID, gtd.Calendar{DueAt: time.Now().Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	j := claim(t, s, itemID)
	if err := s.FinishPush(ctx, j); err != nil {
		t.Fatal(err)
	}
	return u.ID, itemID
}

func claim(t *testing.T, s *PGStore, itemID uuid.UUID) PushJob {
	t.Helper()
	j, err := s.ClaimPush(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if j.ItemID != itemID {
		t.Fatalf("claimed item %s of another test", j.ItemID)
	}
	return j
}

func googleEvent(t *testing.T, pool *pgxpool.Pool, itemID uuid.UUID) (eventID *string, pushDue bool) {
	t.Helper()
	if err := pool.QueryRow(t.Context(),
		`SELECT google_event_id, coalesce(google_push_at <= now(), false) FROM items WHERE id = $1`, itemID,
	).Scan(&eventID, &pushDue); err != nil {
		t.Fatal(err)
	}
	return eventID, pushDue
}

func TestItemMovedOutOfTheCalendarDeletesItsEvent(t *testing.T) {
	pool := postgrestest.Open(t)
	s, g := NewPGStore(pool), gtd.NewService(pool, noWake{})
	userID, itemID := pushedCalendarItem(t, pool, s, g)

	if err := g.Move(t.Context(), userID, itemID, gtd.Someday{}); err != nil {
		t.Fatal(err)
	}
	j := claim(t, s, itemID)
	if !j.Removed || j.EventID == "" || !j.DueAt.IsZero() {
		t.Fatalf("job = %+v, want the event's removal", j)
	}
	if err := s.FinishPush(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if eventID, pushDue := googleEvent(t, pool, itemID); eventID != nil || pushDue {
		t.Fatalf("after the removal: event %v, push due %v; want both forgotten", eventID, pushDue)
	}
	if _, err := s.ClaimPush(t.Context()); !errors.Is(err, ErrNoPushJob) {
		t.Fatalf("claim after the removal err = %v", err)
	}
}

func TestItemBackInTheCalendarDuringItsRemovalKeepsItsEvent(t *testing.T) {
	pool := postgrestest.Open(t)
	s, g := NewPGStore(pool), gtd.NewService(pool, noWake{})
	userID, itemID := pushedCalendarItem(t, pool, s, g)

	if err := g.Move(t.Context(), userID, itemID, gtd.Note{}); err != nil {
		t.Fatal(err)
	}
	j := claim(t, s, itemID)
	if err := g.Move(t.Context(), userID, itemID, gtd.Calendar{DueAt: time.Now().Add(48 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishPush(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if eventID, pushDue := googleEvent(t, pool, itemID); eventID == nil || !pushDue {
		t.Fatalf("event %v, push due %v; want the event kept and put again", eventID, pushDue)
	}
	if j := claim(t, s, itemID); j.Removed {
		t.Fatalf("job = %+v, want the event put back", j)
	}
}

func TestDisconnectForgetsPendingRemovals(t *testing.T) {
	pool := postgrestest.Open(t)
	s, g := NewPGStore(pool), gtd.NewService(pool, noWake{})
	userID, itemID := pushedCalendarItem(t, pool, s, g)

	if err := g.Move(t.Context(), userID, itemID, gtd.Inbox{}); err != nil {
		t.Fatal(err)
	}
	a, err := s.Account(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if deleted, err := s.DeleteAccount(t.Context(), userID, a.ID); err != nil || !deleted {
		t.Fatalf("DeleteAccount = %v, %v", deleted, err)
	}
	if eventID, pushDue := googleEvent(t, pool, itemID); eventID != nil || pushDue {
		t.Fatalf("event %v, push due %v; want both forgotten", eventID, pushDue)
	}
}
