//go:build integration

package gtd

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func TestTagsAndProperties(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID, stranger := newUser(t, pool), newUser(t, pool)
	ctx := t.Context()
	id := capture(t, s, userID, "trip")

	tags, err := s.SetTags(ctx, userID, id, []string{"#Travel", "family", "travel"})
	if err != nil || !slices.Equal(tags, []string{"family", "travel"}) {
		t.Fatalf("set tags = %q, %v", tags, err)
	}
	if _, err := s.SetTags(ctx, stranger, id, []string{"x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's item: err = %v", err)
	}
	if _, err := s.SetTags(ctx, userID, id, []string{"travel"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ItemTags(ctx, userID, id); err != nil || !slices.Equal(got, []string{"travel"}) {
		t.Fatalf("item tags after replace = %q, %v", got, err)
	}
	if got, err := s.ItemTags(ctx, stranger, id); err != nil || len(got) != 0 {
		t.Fatalf("another user sees tags %q, %v", got, err)
	}

	props, err := s.SetProperties(ctx, userID, id, []Property{{" area ", "Work "}, {"priority", "high"}})
	if err != nil || !slices.Equal(props, []Property{{"area", "Work"}, {"priority", "high"}}) {
		t.Fatalf("set properties = %+v, %v", props, err)
	}
	if _, err := s.SetProperties(ctx, userID, id, []Property{{"a", "1"}, {"a", "2"}}); !errors.Is(err, ErrBadProperty) {
		t.Fatalf("repeated key: err = %v", err)
	}
	if _, err := s.SetProperties(ctx, stranger, id, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's item: err = %v", err)
	}

	other := capture(t, s, userID, "report")
	if _, err := s.SetProperties(ctx, userID, other, []Property{{"area", "Home"}}); err != nil {
		t.Fatal(err)
	}
	values, err := s.PropertyValues(ctx, userID)
	if err != nil || !slices.Equal(values["area"], []string{"Home", "Work"}) || len(values["priority"]) != 1 {
		t.Fatalf("property values = %v, %v", values, err)
	}
	if names, err := s.TagNames(ctx, stranger); err != nil || len(names) != 0 {
		t.Fatalf("stranger's tag names = %q, %v", names, err)
	}
}

func TestHashtagsBecomeTags(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)
	ctx := t.Context()

	text := capture(t, s, userID, "buy tickets #Trip #work")
	photo := captureMessage(t, s, userID, Message{MessageID: 1, Content: "receipt #money", Media: &Media{Kind: MediaPhoto, FileID: "p"}})
	uncaptioned := captureMessage(t, s, userID, Message{MessageID: 2, Media: &Media{Kind: MediaPhoto, FileID: "q"}})
	if err := s.SetCaptionPrompt(ctx, userID, uncaptioned, 9); err != nil {
		t.Fatal(err)
	}
	if found, err := s.Caption(ctx, userID, 9, "dance #hobby"); err != nil || !found {
		t.Fatalf("caption: found = %v, %v", found, err)
	}

	for id, want := range map[uuid.UUID][]string{text: {"trip", "work"}, photo: {"money"}, uncaptioned: {"hobby"}} {
		if got, err := s.ItemTags(ctx, userID, id); err != nil || !slices.Equal(got, want) {
			t.Errorf("tags of %s = %q, %v; want %q", id, got, err, want)
		}
	}
	entries, _, err := s.ListPage(ctx, userID, ListInbox, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(entries[0].Tags, []string{"trip", "work"}) || entries[2].Tags == nil {
		t.Fatalf("entry tags = %q, %q", entries[0].Tags, entries[2].Tags)
	}
}
