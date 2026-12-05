// Package postgrestest provides a migrated test database for integration tests.
package postgrestest

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/postgres"
)

// Open connects to BELKA_TEST_DATABASE_URL and applies migrations.
// The database is shared between tests: create rows with unique keys and clean them up.
func Open(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("BELKA_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("BELKA_TEST_DATABASE_URL is required for integration tests")
	}
	ctx := context.Background()
	pool, err := postgres.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}
