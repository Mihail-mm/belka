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
	// Description is the user's own details of the item, beside its title.
	Description string
	Done        bool
	Forward     Forward
	Event       EventDetails
}

// EventDetails is what the Google event an item was pulled from says besides its title
// and time; empty for other items.
type EventDetails struct {
	MeetingURL  string // the video call
	Location    string
	Description string
}

// Context is where a next action can be done (Home, Calls, ...).
type Context struct {
	ID   uuid.UUID
	Name string
}

// itemColumns are the columns scanItem reads.
const itemColumns = `id, list, content, completed_at IS NOT NULL, coalesce(forward_from, ''), coalesce(forward_url, ''),
	coalesce(google_meeting_url, ''), coalesce(google_location, ''), coalesce(google_description, ''),
	coalesce(description, '')`

func scanItem(row pgx.Row) (Item, error) {
	var it Item
	err := row.Scan(&it.ID, &it.List, &it.Content, &it.Done, &it.Forward.From, &it.Forward.URL,
		&it.Event.MeetingURL, &it.Event.Location, &it.Event.Description, &it.Description)
	return it, err
}

// OldestInbox returns the oldest open Inbox item, or ErrInboxEmpty. An item without
// content yet (a voice message being transcribed, media waiting for its caption) is skipped.
func (s *Service) OldestInbox(ctx context.Context, userID uuid.UUID) (Item, error) {
	it, err := scanItem(s.pool.QueryRow(ctx, `
		SELECT `+itemColumns+` FROM items
		WHERE user_id = $1 AND list = 'inbox' AND completed_at IS NULL AND content <> ''
		ORDER BY created_at, id
		LIMIT 1`, userID))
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
	it, err := scanItem(s.pool.QueryRow(ctx,
		`SELECT `+itemColumns+` FROM items WHERE id = $1 AND user_id = $2`, itemID, userID))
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
