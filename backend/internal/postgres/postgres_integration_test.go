//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// openTestDB connects to BELKA_TEST_DATABASE_URL (an empty, disposable database)
// and applies migrations.
func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("BELKA_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("BELKA_TEST_DATABASE_URL is required for integration tests")
	}
	ctx := context.Background()
	pool, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestMigrateIsIdempotent(t *testing.T) {
	pool := openTestDB(t)
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
}

// Several processes (e.g. test packages run in parallel by `go test ./...`) may migrate
// an empty database at the same time. Each round uses a fresh schema, so every
// migrator starts from scratch, exactly like on an empty belka_test.
func TestConcurrentMigrateOnEmptySchema(t *testing.T) {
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

	const rounds, migrators = 5, 4
	for round := range rounds {
		schema := fmt.Sprintf("migrate_race_%d", rand.Uint32())
		if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })

		errs := make([]error, migrators)
		var wg sync.WaitGroup
		for i := range migrators {
			wg.Go(func() {
				pool, err := openInSchema(ctx, url, schema)
				if err != nil {
					errs[i] = err
					return
				}
				defer pool.Close()
				errs[i] = Migrate(ctx, pool)
			})
		}
		wg.Wait()

		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, migrator %d: %v", round, i, err)
			}
		}
	}
}

// openInSchema opens a pool whose connections create and find objects in schema.
func openInSchema(ctx context.Context, url, schema string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	return pgxpool.NewWithConfig(ctx, cfg)
}

// An item must not reference a project that belongs to another user:
// the composite foreign key (project_id, user_id) enforces tenancy in the DB.
func TestItemCannotReferenceForeignProject(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })

	var alice, bob, bobsProject string
	if err := tx.QueryRow(ctx,
		`INSERT INTO users (id, locale) VALUES (gen_random_uuid(), 'en') RETURNING id`).Scan(&alice); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx,
		`INSERT INTO users (id, locale) VALUES (gen_random_uuid(), 'en') RETURNING id`).Scan(&bob); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx,
		`INSERT INTO projects (id, user_id, title, outcome)
		 VALUES (gen_random_uuid(), $1, 'Bob''s project', 'done') RETURNING id`, bob).Scan(&bobsProject); err != nil {
		t.Fatal(err)
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO items (id, user_id, list, content, source, project_id)
		 VALUES (gen_random_uuid(), $1, 'inbox', 'x', 'text', $2)`, alice, bobsProject)

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" { // foreign_key_violation
		t.Fatalf("want foreign_key_violation, got %v", err)
	}
}
