//go:build integration

package google

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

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

	if connected, err := s.Connected(ctx, u.ID); err != nil || connected {
		t.Fatalf("Connected before SaveAccount = %v, %v", connected, err)
	}
	if _, err := s.SealedToken(ctx, u.ID); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("SealedToken before SaveAccount err = %v, want ErrNotConnected", err)
	}
	if saved, err := s.SaveAccount(ctx, u.ID, []byte("first"), "cal-1"); err != nil || !saved {
		t.Fatalf("SaveAccount = %v, %v; want saved", saved, err)
	}
	if saved, err := s.SaveAccount(ctx, u.ID, []byte("second"), "cal-2"); err != nil || saved { // an overlapping sign-in loses
		t.Fatalf("second SaveAccount = %v, %v; want not saved", saved, err)
	}
	if sealed, err := s.SealedToken(ctx, u.ID); err != nil || string(sealed) != "first" {
		t.Fatalf("SealedToken = %q, %v; want the first token", sealed, err)
	}
	if connected, err := s.Connected(ctx, u.ID); err != nil || !connected {
		t.Fatalf("Connected after SaveAccount = %v, %v", connected, err)
	}

	if err := s.DeleteAccount(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if connected, err := s.Connected(ctx, u.ID); err != nil || connected {
		t.Fatalf("Connected after DeleteAccount = %v, %v", connected, err)
	}
}
