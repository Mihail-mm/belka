package gtd

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// List is a GTD list an item belongs to.
type List string

// GTD lists stored in items.list. Projects live in their own table.
const (
	ListInbox    List = "inbox"
	ListTrash    List = "trash"
	ListNotes    List = "notes"
	ListWaiting  List = "waiting"
	ListCalendar List = "calendar"
	ListSomeday  List = "someday"
	ListNext     List = "next"
)

// Errors returned by Service.
var (
	ErrNotFound   = errors.New("item not found")
	ErrInboxEmpty = errors.New("inbox is empty")
)

// Item is a captured thought or action.
type Item struct {
	ID      uuid.UUID
	List    List
	Content string
	Done    bool
}

// Context is where a next action can be done (Home, Calls, ...).
type Context struct {
	ID   uuid.UUID
	Name string
}

// OldestInbox returns the oldest open Inbox item, or ErrInboxEmpty. A voice message
// still being transcribed has no content yet, so it is skipped.
func (s *Service) OldestInbox(ctx context.Context, userID uuid.UUID) (Item, error) {
	var it Item
	err := s.pool.QueryRow(ctx, `
		SELECT id, list, content, completed_at IS NOT NULL FROM items
		WHERE user_id = $1 AND list = 'inbox' AND completed_at IS NULL AND transcription <> 'pending'
		ORDER BY created_at, id
		LIMIT 1`, userID,
	).Scan(&it.ID, &it.List, &it.Content, &it.Done)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, ErrInboxEmpty
	}
	if err != nil {
		return Item{}, fmt.Errorf("oldest inbox item: %w", err)
	}
	return it, nil
}

// Item returns one of the user's items, or ErrNotFound.
func (s *Service) Item(ctx context.Context, userID, itemID uuid.UUID) (Item, error) {
	var it Item
	err := s.pool.QueryRow(ctx,
		`SELECT id, list, content, completed_at IS NOT NULL FROM items WHERE id = $1 AND user_id = $2`, itemID, userID,
	).Scan(&it.ID, &it.List, &it.Content, &it.Done)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, fmt.Errorf("get item: %w", err)
	}
	return it, nil
}

// Contexts returns the user's contexts in display order.
func (s *Service) Contexts(ctx context.Context, userID uuid.UUID) ([]Context, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, name FROM contexts WHERE user_id = $1 ORDER BY position, name`, userID)
	if err != nil {
		return nil, fmt.Errorf("list contexts: %w", err)
	}
	contexts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Context, error) {
		var c Context
		err := row.Scan(&c.ID, &c.Name)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("list contexts: %w", err)
	}
	return contexts, nil
}
