//go:build integration

package postgres

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Mihail-mm/belka/backend/internal/rituals"
	"github.com/Mihail-mm/belka/backend/migrations"
)

// freshSchema returns a pool on a new empty schema and a goose provider over it.
func freshSchema(t *testing.T) (*pgxpool.Pool, *goose.Provider) {
	t.Helper()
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
	schema := fmt.Sprintf("migrate_%d", rand.Uint32())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })

	pool, err := openInSchema(ctx, url, schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	return pool, provider
}

// Users registered before 00003 get their rituals at the next default times
// (daily 21:00, weekly Sunday 18:00 local); rolling back removes them.
func TestRitualsMigrationSchedulesExistingUsers(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale, timezone) VALUES
			('00000000-0000-7000-8000-000000000001', 'en', 'Asia/Tbilisi'),
			('00000000-0000-7000-8000-000000000002', 'en', 'America/New_York');
		INSERT INTO user_settings (user_id) VALUES
			('00000000-0000-7000-8000-000000000001'), ('00000000-0000-7000-8000-000000000002');
		UPDATE users SET bot_blocked_at = now() WHERE id = '00000000-0000-7000-8000-000000000002';`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 3); err != nil {
		t.Fatal(err)
	}
	migratedAt := time.Now()

	rows, err := pool.Query(ctx, `SELECT user_id::text, kind, fire_at FROM reminders ORDER BY kind`)
	if err != nil {
		t.Fatal(err)
	}
	type ritual struct { // fields exported for pgx.RowToStructByPos
		User, Kind string
		At         time.Time
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ritual])
	if err != nil {
		t.Fatal(err)
	}
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	const user = "00000000-0000-7000-8000-000000000001" // the user who blocked the bot gets none
	want := []ritual{
		{user, rituals.KindDaily, rituals.NextDaily(migratedAt, tbilisi, rituals.Clock{Hour: 21})},
		{user, rituals.KindWeekly, rituals.NextWeekly(migratedAt, tbilisi, time.Sunday, rituals.Clock{Hour: 18})},
	}
	if len(got) != len(want) {
		t.Fatalf("rituals = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].User != want[i].User || got[i].Kind != want[i].Kind || !got[i].At.Equal(want[i].At) {
			t.Errorf("ritual %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	if _, err := provider.DownTo(ctx, 2); err != nil {
		t.Fatalf("roll back to 00002: %v", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reminders`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("reminders after rollback = %d, %v; want 0", left, err)
	}
}

// Rolling back 00002 must work after a context was deleted: completed next actions
// without a context have to satisfy the restored CHECK of 00001.
func TestRollbackContextDeletionAfterContextWasDeleted(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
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

// 00012 turns each non-empty note into the item's first comment; rolling back joins
// the comments into the note again.
func TestCommentsMigrationKeepsNotes(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale) VALUES ('00000000-0000-7000-8000-000000000001', 'en');
		INSERT INTO items (id, user_id, list, content, source, notes) VALUES
			('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001',
			 'inbox', 'trip', 'text', 'passport'),
			('00000000-0000-7000-8000-000000000003', '00000000-0000-7000-8000-000000000001',
			 'inbox', 'plain', 'text', '');`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT item_id::text, body FROM item_comments`)
	if err != nil {
		t.Fatal(err)
	}
	type comment struct{ Item, Body string }
	got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[comment])
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (comment{"00000000-0000-7000-8000-000000000002", "passport"}) {
		t.Fatalf("comments = %+v, want the one note", got)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO item_comments (id, item_id, body, created_at)
		VALUES (gen_random_uuid(), '00000000-0000-7000-8000-000000000002', 'tickets', now() + interval '1 minute')`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 11); err != nil {
		t.Fatalf("roll back to 00011: %v", err)
	}
	var notes string
	if err := pool.QueryRow(ctx, `SELECT notes FROM items WHERE id = '00000000-0000-7000-8000-000000000002'`).Scan(&notes); err != nil || notes != "passport\n\ntickets" {
		t.Fatalf("notes after rollback = %q, %v", notes, err)
	}
}

// 00013 rolls back with tags and properties in place, and applies again.
func TestTagsMigrationRollsBack(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale) VALUES ('00000000-0000-7000-8000-000000000001', 'en');
		INSERT INTO items (id, user_id, list, content, source) VALUES
			('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'inbox', 'trip', 'text');
		INSERT INTO item_tags VALUES ('00000000-0000-7000-8000-000000000002', 'travel');
		INSERT INTO item_properties VALUES ('00000000-0000-7000-8000-000000000002', 'area', 'Work');`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 12); err != nil {
		t.Fatalf("roll back to 00012: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}
}

// 00014 rolls back with event details in place, and applies again.
func TestEventDetailsMigrationRollsBack(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale) VALUES ('00000000-0000-7000-8000-000000000001', 'en');
		INSERT INTO items (id, user_id, list, content, source, google_meeting_url, google_location, google_description) VALUES
			('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'inbox', 'standup', 'text',
			 'https://zoom.us/j/1', 'Room 4', 'Agenda');`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 13); err != nil {
		t.Fatalf("roll back to 00013: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}
}

// 00015 gives existing users their first agendas (not those who blocked the bot) and
// rolls back without them.
func TestAgendaMigrationSchedulesExistingUsers(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 14); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale, timezone) VALUES
			('00000000-0000-7000-8000-000000000001', 'en', 'Asia/Tbilisi'),
			('00000000-0000-7000-8000-000000000002', 'en', 'America/New_York');
		INSERT INTO user_settings (user_id) VALUES
			('00000000-0000-7000-8000-000000000001'), ('00000000-0000-7000-8000-000000000002');
		UPDATE users SET bot_blocked_at = now() WHERE id = '00000000-0000-7000-8000-000000000002';`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 15); err != nil {
		t.Fatal(err)
	}
	migratedAt := time.Now()

	rows, err := pool.Query(ctx, `SELECT user_id::text, kind, fire_at FROM reminders ORDER BY kind`)
	if err != nil {
		t.Fatal(err)
	}
	type ritual struct {
		User, Kind string
		At         time.Time
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ritual])
	if err != nil {
		t.Fatal(err)
	}
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	const user = "00000000-0000-7000-8000-000000000001"
	want := []ritual{
		{user, rituals.KindEvening, rituals.NextDaily(migratedAt, tbilisi, rituals.Clock{Hour: 21})},
		{user, rituals.KindMorning, rituals.NextDaily(migratedAt, tbilisi, rituals.Clock{Hour: 8})},
	}
	if len(got) != len(want) {
		t.Fatalf("rituals = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].User != want[i].User || got[i].Kind != want[i].Kind || !got[i].At.Equal(want[i].At) {
			t.Errorf("ritual %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	if _, err := provider.DownTo(ctx, 14); err != nil {
		t.Fatalf("roll back to 00014: %v", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reminders`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("reminders after rollback = %d, %v; want 0", left, err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}
}

// 00016 rolls back with a plan and a running timer in place, and applies again.
func TestDayPlanMigrationRollsBack(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale) VALUES ('00000000-0000-7000-8000-000000000001', 'en');
		INSERT INTO items (id, user_id, list, content, source) VALUES
			('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'someday', 'report', 'text');
		INSERT INTO day_plan (user_id, day, item_id) VALUES
			('00000000-0000-7000-8000-000000000001', '2026-12-17', '00000000-0000-7000-8000-000000000002');
		INSERT INTO time_entries (id, user_id, item_id, day, started_at) VALUES
			('00000000-0000-7000-8000-000000000003', '00000000-0000-7000-8000-000000000001',
			 '00000000-0000-7000-8000-000000000002', '2026-12-17', now());`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 15); err != nil {
		t.Fatalf("roll back to 00015: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}
}

func TestItemDescriptionMigrationRollsBack(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale) VALUES ('00000000-0000-7000-8000-000000000001', 'en');
		INSERT INTO items (id, user_id, list, content, source, description) VALUES
			('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'inbox', 'report', 'text', 'details');`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 16); err != nil {
		t.Fatalf("roll back to 00016: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}
}

func TestTrashedAtMigrationRollsBack(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 17); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale) VALUES ('00000000-0000-7000-8000-000000000001', 'en');
		INSERT INTO items (id, user_id, list, content, source) VALUES
			('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'trash', 'junk', 'text');`,
	); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	var backfilled bool
	if err := pool.QueryRow(ctx, `SELECT trashed_at IS NOT NULL FROM items`).Scan(&backfilled); err != nil || !backfilled {
		t.Fatalf("trashed item without trashed_at (%v)", err)
	}
	if _, err := provider.DownTo(ctx, 17); err != nil {
		t.Fatalf("roll back to 00017: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}
}

func TestRecurrenceMigrationRollsBack(t *testing.T) {
	pool, provider := freshSchema(t)
	ctx := t.Context()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, locale) VALUES ('00000000-0000-7000-8000-000000000001', 'en');
		INSERT INTO items (id, user_id, list, content, source, due_at, recurrence, recurrence_day) VALUES
			('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'calendar', 'rent', 'text',
			 now(), 'monthly', 31);`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE items SET recurrence_day = NULL`); err == nil {
		t.Fatal("a monthly item without its day was accepted")
	}
	if _, err := provider.DownTo(ctx, 18); err != nil {
		t.Fatalf("roll back to 00018: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}
}
