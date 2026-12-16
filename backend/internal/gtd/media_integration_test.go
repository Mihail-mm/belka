//go:build integration

package gtd

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func captureMessage(t *testing.T, s *Service, userID uuid.UUID, m Message) uuid.UUID {
	t.Helper()
	id, created, err := s.CaptureMessage(t.Context(), userID, m)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("a single message must create an item")
	}
	return id
}

func TestCaptureMessageKeepsMediaAndForward(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)

	photo := Media{Kind: MediaPhoto, FileID: "photo-file"}
	forward := Forward{From: "Go News", URL: "https://t.me/gonews/7"}
	id := captureMessage(t, s, userID, Message{Content: " receipt ", Media: &photo, MessageID: 3, Forward: forward})

	item, err := s.Item(t.Context(), userID, id)
	if err != nil {
		t.Fatal(err)
	}
	if item.List != ListInbox || item.Content != "receipt" || item.Forward != forward {
		t.Fatalf("item = %+v", item)
	}
	media, err := s.Media(t.Context(), userID, id)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(media, []Media{photo}) {
		t.Fatalf("media = %+v", media)
	}

	textID := captureMessage(t, s, userID, Message{Content: "forwarded text", MessageID: 4, Forward: Forward{From: "Ann"}})
	var source string
	if err := pool.QueryRow(t.Context(), `SELECT source FROM items WHERE id = $1`, textID).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if source != "text" {
		t.Fatalf("a forwarded text has source %q, want text", source)
	}
	if _, _, err := s.CaptureMessage(t.Context(), userID, Message{MessageID: 5}); !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("a message with neither text nor media: err = %v", err)
	}
}

// Telegram delivers an album as separate messages, handled in parallel.
func TestParallelAlbumBecomesOneItem(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)

	const n = 5
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		ids     = map[uuid.UUID]bool{}
		created int
	)
	for i := 1; i <= n; i++ {
		wg.Go(func() {
			m := Message{Media: &Media{Kind: MediaPhoto, FileID: "f" + strconv.Itoa(i)}, MessageID: i, MediaGroupID: "album"}
			if i == 3 {
				m.Content = "trip"
			}
			id, isNew, err := s.CaptureMessage(t.Context(), userID, m)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			ids[id] = true
			if isNew {
				created++
			}
		})
	}
	wg.Wait()
	if len(ids) != 1 || created != 1 {
		t.Fatalf("album made items %v, %d created; want one", ids, created)
	}
	id := slices.Collect(maps.Keys(ids))[0]
	item, err := s.Item(t.Context(), userID, id)
	if err != nil {
		t.Fatal(err)
	}
	if item.Content != "trip" {
		t.Fatalf("album content = %q, want the caption", item.Content)
	}
	media, err := s.Media(t.Context(), userID, id)
	if err != nil {
		t.Fatal(err)
	}
	want := []Media{{Kind: MediaPhoto, FileID: "f1"}, {Kind: MediaPhoto, FileID: "f2"}, {Kind: MediaPhoto, FileID: "f3"}, {Kind: MediaPhoto, FileID: "f4"}, {Kind: MediaPhoto, FileID: "f5"}}
	if !slices.Equal(media, want) {
		t.Fatalf("media = %+v, want in message order", media)
	}
}

func TestUncaptionedMediaWaitsForCaption(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)

	id := captureMessage(t, s, userID, Message{Media: &Media{Kind: MediaVideo, FileID: "clip"}, MessageID: 1})
	if _, err := s.OldestInbox(t.Context(), userID); !errors.Is(err, ErrInboxEmpty) {
		t.Fatalf("an item without caption is offered for clarifying: err = %v", err)
	}
	if err := s.SetCaptionPrompt(t.Context(), userID, id, 77); err != nil {
		t.Fatal(err)
	}
	if found, err := s.Caption(t.Context(), userID, 78, "wrong prompt"); err != nil || found {
		t.Fatalf("reply to another message: found %v, err %v", found, err)
	}
	if found, err := s.Caption(t.Context(), newUser(t, pool), 77, "other user"); err != nil || found {
		t.Fatalf("another user's reply: found %v, err %v", found, err)
	}
	if found, err := s.Caption(t.Context(), userID, 77, " dance class "); err != nil || !found {
		t.Fatalf("caption: found %v, err %v", found, err)
	}

	item, err := s.OldestInbox(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if item.ID != id || item.Content != "dance class" {
		t.Fatalf("oldest inbox = %+v", item)
	}
	if found, err := s.Caption(t.Context(), userID, 77, "again"); err != nil || found {
		t.Fatalf("a prompt answers once: found %v, err %v", found, err)
	}
}

func TestEntryHasMedia(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)

	clarified(t, s, userID, "plain", Note{})
	id := captureMessage(t, s, userID, Message{Content: "receipt", Media: &Media{Kind: MediaPhoto, FileID: "p"}, MessageID: 1})
	if err := s.Clarify(t.Context(), userID, id, Note{}); err != nil {
		t.Fatal(err)
	}

	entries, _, err := s.ListPage(t.Context(), userID, ListNotes, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range entries {
		got[e.Content] = e.Cover != nil
	}
	if len(got) != 2 || got["plain"] || !got["receipt"] {
		t.Fatalf("has a cover = %v", got)
	}
}
