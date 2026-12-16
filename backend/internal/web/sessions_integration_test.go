//go:build integration

package web

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

type noWake struct{}

func (noWake) Wake() {}

func TestPGSessions(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	telegramID := rand.Int64()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, telegramID, i18n.RU)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	s := NewPGSessions(pool)

	token, err := s.Create(ctx, u.ID, telegramID)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := s.Session(ctx, token)
	if err != nil || sess.User != u || sess.TelegramID != telegramID {
		t.Fatalf("session = %+v, %v; want user %+v", sess, err, u)
	}
	if _, err := s.Session(ctx, token+"x"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("unknown token: err = %v", err)
	}

	if _, err := pool.Exec(ctx, `UPDATE web_sessions SET expires_at = now() - interval '1 second' WHERE user_id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("expired session: err = %v", err)
	}
	fresh, err := s.Create(ctx, u.ID, telegramID)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM web_sessions WHERE user_id = $1`, u.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("sessions = %d, want the expired one dropped", count)
	}
	if err := s.Delete(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, fresh); !errors.Is(err, ErrNoSession) {
		t.Fatalf("deleted session: err = %v", err)
	}
}
