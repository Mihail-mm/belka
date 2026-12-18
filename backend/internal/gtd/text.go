package gtd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SetText replaces an item's title and description. A new title of a calendar item is
// pushed to its Google event; an event of the user's main Google calendar is read-only.
// Returns ErrEmptyContent for an empty title and ErrNotFound for another user's item.
func (s *Service) SetText(ctx context.Context, userID, itemID uuid.UUID, title, description string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return ErrEmptyContent
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return setText(ctx, tx, userID, itemID, title, strings.TrimSpace(description))
	})
}

// Retitle gives an item a shorter title and keeps the rest of the old text in the
// description: the old text without the new title when it starts with it, the whole
// old text otherwise, before what the description already says.
func (s *Service) Retitle(ctx context.Context, userID, itemID uuid.UUID, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return ErrEmptyContent
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var content, description string
		err := tx.QueryRow(ctx,
			`SELECT content, coalesce(description, '') FROM items WHERE id = $1 AND user_id = $2 FOR UPDATE`,
			itemID, userID).Scan(&content, &description)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		return setText(ctx, tx, userID, itemID, title, joinParagraphs(restAfter(content, title), description))
	})
}

func setText(ctx context.Context, tx pgx.Tx, userID, itemID uuid.UUID, title, description string) error {
	var googleCalendar *string
	err := tx.QueryRow(ctx,
		`SELECT google_calendar FROM items WHERE id = $1 AND user_id = $2 FOR UPDATE`, itemID, userID,
	).Scan(&googleCalendar)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock item: %w", err)
	}
	if googleCalendar != nil && *googleCalendar == calendarPrimary {
		return ErrReadOnly
	}
	if _, err := tx.Exec(ctx, `
		UPDATE items SET description = NULLIF($4, ''),
		       google_push_at = CASE WHEN list = 'calendar' AND completed_at IS NULL AND content <> $3
		                             THEN now() ELSE google_push_at END,
		       content = $3, updated_at = now()
		WHERE id = $1 AND user_id = $2`, itemID, userID, title, description,
	); err != nil {
		return fmt.Errorf("set item text: %w", err)
	}
	return nil
}

// restAfter is what text says besides title: text without title when it starts with it.
func restAfter(text, title string) string {
	if rest, ok := strings.CutPrefix(text, title); ok {
		return strings.TrimLeft(rest, " \t\n.,;:—–-")
	}
	return text
}

func joinParagraphs(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "\n\n")
}
