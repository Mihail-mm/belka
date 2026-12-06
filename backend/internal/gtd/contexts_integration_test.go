//go:build integration

package gtd

import (
	"errors"
	"strings"
	"testing"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func TestAddAndRenameContext(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)

	shop, err := s.AddContext(ctx, user, "  Shop ")
	if err != nil {
		t.Fatal(err)
	}
	contexts, err := s.Contexts(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if got := contexts[len(contexts)-1]; got != shop || shop.Name != "Shop" {
		t.Fatalf("last context = %+v, want the added %+v named Shop", got, shop)
	}

	if _, err := s.AddContext(ctx, user, "shop"); !errors.Is(err, ErrContextNameTaken) {
		t.Fatalf("duplicate name: got %v, want ErrContextNameTaken", err)
	}
	for _, bad := range []string{" ", strings.Repeat("я", maxContextName+1)} {
		if _, err := s.AddContext(ctx, user, bad); !errors.Is(err, ErrContextName) {
			t.Fatalf("name %q: got %v, want ErrContextName", bad, err)
		}
	}

	if err := s.RenameContext(ctx, user, shop.ID, "Market"); err != nil {
		t.Fatal(err)
	}
	if c, err := s.Context(ctx, user, shop.ID); err != nil || c.Name != "Market" {
		t.Fatalf("after rename = %+v, %v", c, err)
	}
	if err := s.RenameContext(ctx, user, shop.ID, contexts[0].Name); !errors.Is(err, ErrContextNameTaken) {
		t.Fatalf("rename to a taken name: got %v, want ErrContextNameTaken", err)
	}
	if err := s.RenameContext(ctx, newUser(t, pool), shop.ID, "Mine"); !errors.Is(err, ErrContextNotFound) {
		t.Fatalf("rename another user's context: got %v, want ErrContextNotFound", err)
	}
}

func TestAddContextLimit(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	contexts, err := s.Contexts(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(contexts); i < MaxContexts; i++ {
		if _, err := s.AddContext(t.Context(), user, "c"+string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddContext(t.Context(), user, "one more"); !errors.Is(err, ErrTooManyContexts) {
		t.Fatalf("got %v, want ErrTooManyContexts", err)
	}
}

func TestDeleteContext(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	errand, err := s.AddContext(ctx, user, "Errands")
	if err != nil {
		t.Fatal(err)
	}

	open := clarified(t, s, user, "buy stamps", Next{ContextID: errand.ID})
	if err := s.DeleteContext(ctx, user, errand.ID); !errors.Is(err, ErrContextInUse) {
		t.Fatalf("delete with an open action: got %v, want ErrContextInUse", err)
	}

	// Once the action is done, the context can go; the done action stays, without a context.
	if err := s.Complete(ctx, user, open); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteContext(ctx, user, errand.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Context(ctx, user, errand.ID); !errors.Is(err, ErrContextNotFound) {
		t.Fatalf("deleted context: got %v, want ErrContextNotFound", err)
	}
	var contextGone bool
	if err := pool.QueryRow(ctx, `SELECT context_id IS NULL FROM items WHERE id = $1`, open).Scan(&contextGone); err != nil || !contextGone {
		t.Fatalf("done action: context_id IS NULL = %v, %v", contextGone, err)
	}

	if err := s.DeleteContext(ctx, user, errand.ID); !errors.Is(err, ErrContextNotFound) {
		t.Fatalf("delete twice: got %v, want ErrContextNotFound", err)
	}
}

func TestLastContextCannotBeDeleted(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	contexts, err := s.Contexts(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range contexts[1:] {
		if err := s.DeleteContext(ctx, user, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteContext(ctx, user, contexts[0].ID); !errors.Is(err, ErrLastContext) {
		t.Fatalf("got %v, want ErrLastContext", err)
	}
	if _, err := s.Context(ctx, user, contexts[0].ID); err != nil {
		t.Fatalf("the last context is gone: %v", err)
	}
}
