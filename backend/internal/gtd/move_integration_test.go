//go:build integration

package gtd

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

// itemState is what Move must reset: the fields of every list and the pending reminders.
type itemState struct {
	List         List
	ContextID    *uuid.UUID
	ProjectID    *uuid.UUID
	DueAt        *time.Time
	WaitingFor   *string
	ExpectedAt   *time.Time
	ReminderKind []string
}

func stateOf(t *testing.T, pool *pgxpool.Pool, itemID uuid.UUID) itemState {
	t.Helper()
	var s itemState
	if err := pool.QueryRow(t.Context(), `
		SELECT list, context_id, project_id, due_at, waiting_for, waiting_expected_at,
		       coalesce((SELECT array_agg(kind ORDER BY kind) FROM reminders
		                 WHERE item_id = i.id AND sent_at IS NULL), '{}')
		FROM items i WHERE id = $1`, itemID,
	).Scan(&s.List, &s.ContextID, &s.ProjectID, &s.DueAt, &s.WaitingFor, &s.ExpectedAt, &s.ReminderKind); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMoveResetsTheOldList(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)
	ctx := t.Context()
	tomorrow := time.Now().Add(24 * time.Hour).Truncate(time.Microsecond)

	id := clarified(t, s, userID, "call Nino", Waiting{For: "Nino", ExpectedAt: tomorrow})
	if got := stateOf(t, pool, id); len(got.ReminderKind) != 1 {
		t.Fatalf("waiting item reminders = %v", got.ReminderKind)
	}

	if err := s.Move(ctx, userID, id, Calendar{DueAt: tomorrow}); err != nil {
		t.Fatal(err)
	}
	got := stateOf(t, pool, id)
	if got.List != ListCalendar || got.WaitingFor != nil || got.ExpectedAt != nil ||
		got.DueAt == nil || !got.DueAt.Equal(tomorrow) || len(got.ReminderKind) != 1 || got.ReminderKind[0] != "item_due" {
		t.Fatalf("waiting → calendar: %+v", got)
	}

	if err := s.Move(ctx, userID, id, Someday{}); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, pool, id); got.List != ListSomeday || got.DueAt != nil || len(got.ReminderKind) != 0 {
		t.Fatalf("calendar → someday: %+v", got)
	}

	if err := s.Move(ctx, userID, id, Inbox{}); err != nil {
		t.Fatal(err)
	}
	if item, err := s.OldestInbox(ctx, userID); err != nil || item.ID != id {
		t.Fatalf("someday → inbox: oldest inbox %+v, %v", item, err)
	}
}

func TestMoveKeepsTheProjectOnlyBetweenContexts(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)
	ctx := t.Context()
	contexts, err := s.Contexts(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}

	id := clarified(t, s, userID, "renovation", Project{Outcome: "new kitchen", FirstStep: "call the builder", FirstContextID: contexts[0].ID})
	if err := s.Move(ctx, userID, id, Next{ContextID: contexts[1].ID}); err != nil {
		t.Fatal(err)
	}
	got := stateOf(t, pool, id)
	if got.ContextID == nil || *got.ContextID != contexts[1].ID || got.ProjectID == nil {
		t.Fatalf("next → next: %+v, want the new context and the same project", got)
	}

	if err := s.Move(ctx, userID, id, Waiting{For: "builder"}); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, pool, id); got.List != ListWaiting || got.ContextID != nil || got.ProjectID != nil {
		t.Fatalf("next → waiting: %+v", got)
	}
}

func TestMoveRefusesClosedAndReadOnlyItems(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)
	ctx := t.Context()

	trashed := clarified(t, s, userID, "junk", Trash{})
	done := clarified(t, s, userID, "done", DoneNow{})
	var google uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO items (id, user_id, list, content, source, due_at, google_event_id, google_calendar, google_synced_at)
		VALUES (gen_random_uuid(), $1, 'calendar', 'team sync', 'google', now(), 'evt1', 'primary', now())
		RETURNING id`, userID,
	).Scan(&google); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		id   uuid.UUID
		want error
	}{
		{"trashed", trashed, ErrNotOpen},
		{"completed", done, ErrNotOpen},
		{"missing", uuid.New(), ErrNotOpen},
		{"another user's", capture(t, s, newUser(t, pool), "theirs"), ErrNotOpen},
		{"main Google calendar", google, ErrReadOnly},
	}
	for _, c := range cases {
		if err := s.Move(ctx, userID, c.id, Someday{}); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
	if err := s.Clarify(ctx, userID, capture(t, s, userID, "new"), Inbox{}); err == nil {
		t.Error("an inbox item was clarified into the inbox")
	}
}

func TestNotes(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)
	ctx := t.Context()

	id := capture(t, s, userID, "trip")
	capture(t, s, userID, "plain")
	if err := s.SetNotes(ctx, userID, id, "passport, tickets"); err != nil {
		t.Fatal(err)
	}
	item, err := s.Item(ctx, userID, id)
	if err != nil || item.Notes != "passport, tickets" {
		t.Fatalf("item = %+v, %v", item, err)
	}
	if err := s.SetNotes(ctx, newUser(t, pool), id, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's item: err = %v", err)
	}

	entries, _, err := s.ListPage(ctx, userID, ListInbox, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || !entries[0].HasNotes || entries[1].HasNotes {
		t.Fatalf("inbox entries = %+v, want only the first with notes", entries)
	}
}

func TestEntryCoverIsTheFirstMedia(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)

	video := Media{Kind: MediaVideo, FileID: "clip", ThumbFileID: "clip-thumb"}
	captureMessage(t, s, userID, Message{Content: "dance", Media: &video, MessageID: 1, MediaGroupID: "a"})
	if _, _, err := s.CaptureMessage(t.Context(), userID,
		Message{Media: &Media{Kind: MediaPhoto, FileID: "pic"}, MessageID: 2, MediaGroupID: "a"}); err != nil {
		t.Fatal(err)
	}

	entries, _, err := s.ListPage(t.Context(), userID, ListInbox, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Cover == nil || *entries[0].Cover != video {
		t.Fatalf("entries = %+v, want the video with its thumbnail as the cover", entries)
	}
}
