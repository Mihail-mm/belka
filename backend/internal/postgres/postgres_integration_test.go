//go:build integration

package postgres

import (
	"context"
	"errors"
	"os"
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
