//go:build integration

package telegram

import (
	"context"
	"math/rand/v2"
	"testing"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

type noWake struct{}

func (noWake) Wake() {}

func TestPGDialogsRoundTrip(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	u, err := identity.NewService(pool, noWake{}).RegisterTelegram(ctx, rand.Int64(), i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	s := NewPGDialogs(pool)

	if d, err := s.Load(ctx, u.ID); err != nil || d.Step != stepNone {
		t.Fatalf("Load without dialog = %+v, %v; want zero dialog", d, err)
	}

	first := Dialog{ItemID: uuid.New(), Step: stepOutcome}
	if err := s.Save(ctx, u.ID, first); err != nil {
		t.Fatal(err)
	}
	second := Dialog{ItemID: first.ItemID, Step: stepFirstStep, PromptID: 17, Outcome: "done", Plan: "plan"}
	if err := s.Save(ctx, u.ID, second); err != nil { // overwrites
		t.Fatal(err)
	}
	if got, err := s.Load(ctx, u.ID); err != nil || got != second {
		t.Fatalf("Load = %+v, %v; want %+v", got, err, second)
	}

	if err := s.Clear(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Load(ctx, u.ID); err != nil || d.Step != stepNone {
		t.Fatalf("Load after Clear = %+v, %v; want zero dialog", d, err)
	}
}
