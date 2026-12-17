//go:build integration

package gtd

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func TestComments(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID, stranger := newUser(t, pool), newUser(t, pool)
	ctx := t.Context()
	id := capture(t, s, userID, "trip")
	capture(t, s, userID, "plain")

	first, err := s.AddComment(ctx, userID, id, "  passport ")
	if err != nil || first.Body != "passport" || first.EditedAt != nil {
		t.Fatalf("add = %+v, %v", first, err)
	}
	if _, err := s.AddComment(ctx, userID, id, "tickets"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddComment(ctx, userID, id, " "); !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("empty comment: err = %v", err)
	}
	if _, err := s.AddComment(ctx, stranger, id, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's item: err = %v", err)
	}

	edited, err := s.EditComment(ctx, userID, first.ID, "passport, visa")
	if err != nil || edited.Body != "passport, visa" || edited.EditedAt == nil || !edited.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("edit = %+v, %v", edited, err)
	}
	if _, err := s.EditComment(ctx, stranger, first.ID, "x"); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("edit another user's comment: err = %v", err)
	}
	if err := s.DeleteComment(ctx, stranger, first.ID); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("delete another user's comment: err = %v", err)
	}

	comments, err := s.Comments(ctx, userID, id)
	if err != nil || len(comments) != 2 || comments[0].Body != "passport, visa" || comments[1].Body != "tickets" {
		t.Fatalf("comments = %+v, %v", comments, err)
	}
	if others, err := s.Comments(ctx, stranger, id); err != nil || len(others) != 0 {
		t.Fatalf("another user sees %+v, %v", others, err)
	}

	entries, _, err := s.ListPage(ctx, userID, ListInbox, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Comments != 2 || entries[1].Comments != 0 {
		t.Fatalf("inbox entries = %+v, want 2 comments on the first", entries)
	}

	if err := s.DeleteComment(ctx, userID, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteComment(ctx, userID, uuid.New()); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("delete twice: err = %v", err)
	}
}
