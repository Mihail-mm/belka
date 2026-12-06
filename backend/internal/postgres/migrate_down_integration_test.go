//go:build integration

package postgres

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Mihail-mm/belka/backend/migrations"
)

// Rolling back 00002 must work after a context was deleted: completed next actions
// without a context have to satisfy the restored CHECK of 00001.
func TestRollbackContextDeletionAfterContextWasDeleted(t *testing.T) {
	url := os.Getenv("BELKA_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("BELKA_TEST_DATABASE_URL is required for integration tests")
	}
	ctx := t.Context()
	admin, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("rollback_%d", rand.Uint32())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })

	pool, err := openInSchema(ctx, url, schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}

	// A user with two contexts and a done next action in the one that gets deleted.
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale) VALUES ('00000000-0000-7000-8000-000000000001', 'en');
		INSERT INTO contexts (id, user_id, name, position) VALUES
			('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'Home', 1),
			('00000000-0000-7000-8000-000000000003', '00000000-0000-7000-8000-000000000001', 'Errands', 2);
		INSERT INTO items (id, user_id, list, content, source, context_id, completed_at) VALUES
			('00000000-0000-7000-8000-000000000004', '00000000-0000-7000-8000-000000000001',
			 'next', 'buy stamps', 'text', '00000000-0000-7000-8000-000000000003', now());
		DELETE FROM contexts WHERE id = '00000000-0000-7000-8000-000000000003';`,
	); err != nil {
		t.Fatal(err)
	}

	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 1); err != nil {
		t.Fatalf("roll back to 00001: %v", err)
	}

	// The done action is kept, under the placeholder context.
	var name string
	if err := pool.QueryRow(ctx,
		`SELECT c.name FROM items i JOIN contexts c ON c.id = i.context_id
		 WHERE i.id = '00000000-0000-7000-8000-000000000004'`,
	).Scan(&name); err != nil {
		t.Fatalf("done action after rollback: %v", err)
	}
	if name != "(deleted)" {
		t.Fatalf("context after rollback = %q, want (deleted)", name)
	}

	// Up again works on the rolled-back data.
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}
}
