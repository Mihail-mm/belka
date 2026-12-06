//go:build integration

package identity

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func TestRegisterTelegram(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool)
	ctx := t.Context()
	tgID := rand.Int64() // unique per run; the test database is shared between tests

	u, err := s.RegisterTelegram(ctx, tgID, i18n.RU)
	if err != nil {
		t.Fatal(err)
	}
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

	if _, err := s.RegisterTelegram(ctx, tgID, i18n.EN); !errors.Is(err, ErrAlreadyRegistered) {
		t.Fatalf("second RegisterTelegram: got %v, want ErrAlreadyRegistered", err)
	}
}

func TestFindByTelegramIDNotFound(t *testing.T) {
	s := NewService(postgrestest.Open(t))
	if _, err := s.FindByTelegramID(t.Context(), rand.Int64()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}
