//go:build integration

package gtd

import (
	"context"
	"math/rand/v2"
	"testing"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func TestCaptureTextGoesToInbox(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	u, err := identity.NewService(pool, &wakes{}).RegisterTelegram(ctx, rand.Int64(), i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })

	id, err := NewService(pool, &wakes{}).CaptureText(ctx, u.ID, "  buy milk  ")
	if err != nil {
		t.Fatal(err)
	}

	var list, content, source string
	if err := pool.QueryRow(ctx,
		`SELECT list, content, source FROM items WHERE id = $1 AND user_id = $2`, id, u.ID,
	).Scan(&list, &content, &source); err != nil {
		t.Fatal(err)
	}
	if list != "inbox" || content != "buy milk" || source != "text" {
		t.Fatalf("item = (%s, %q, %s), want (inbox, \"buy milk\", text)", list, content, source)
	}
}
