package gtd

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Move applies a decision to an open item of any list, as if it were clarified again:
// what belonged to its old list (context, project, date, whom it waits for, pending
// reminders) is dropped first. A next action moved to another context stays in its
// project. An item that leaves the calendar is marked for a push, which deletes its
// Google event. Returns ErrNotOpen for a completed, trashed or missing item and
// ErrReadOnly for an event of the user's main Google calendar.
func (s *Service) Move(ctx context.Context, userID, itemID uuid.UUID, d Decision) error {
	if err := validate(d); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			content        string
			list           List
			googleCalendar *string
		)
		err := tx.QueryRow(ctx, `
			SELECT content, list, google_calendar FROM items
			WHERE id = $1 AND user_id = $2 AND completed_at IS NULL
			FOR UPDATE`, itemID, userID,
		).Scan(&content, &list, &googleCalendar)
		if errors.Is(err, pgx.ErrNoRows) || list == ListTrash {
			return ErrNotOpen
		}
		if err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		if googleCalendar != nil && *googleCalendar == calendarPrimary {
			return ErrReadOnly
		}
		if err := resetToInbox(ctx, tx, userID, itemID, isNext(d)); err != nil {
			return err
		}
		return apply(ctx, tx, userID, itemID, content, d)
	})
	if err != nil {
		return err
	}
	if addsReminder(d) {
		s.scheduler.Wake()
	}
	return nil
}

// calendarPrimary marks a read-only copy of an event of the user's main Google calendar.
const calendarPrimary = "primary"

func isNext(d Decision) bool {
	_, ok := d.(Next)
	return ok
}

// resetToInbox drops what belonged to the item's list, so apply starts from an Inbox item.
func resetToInbox(ctx context.Context, tx pgx.Tx, userID, itemID uuid.UUID, keepProject bool) error {
	if _, err := tx.Exec(ctx, `
		UPDATE items SET list = 'inbox', context_id = NULL,
		       project_id = CASE WHEN $3 THEN project_id END,
		       due_at = NULL, due_all_day = false,
		       waiting_for = NULL, waiting_since = NULL, waiting_expected_at = NULL,
		       google_push_at = CASE WHEN google_calendar = 'belka' THEN now() ELSE google_push_at END,
		       google_push_attempts = 0, updated_at = now()
		WHERE id = $1 AND user_id = $2`, itemID, userID, keepProject,
	); err != nil {
		return fmt.Errorf("reset item: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM reminders WHERE item_id = $1 AND user_id = $2 AND sent_at IS NULL`, itemID, userID,
	); err != nil {
		return fmt.Errorf("cancel reminders: %w", err)
	}
	return nil
}

// SetNotes replaces the notes of one of the user's items; ErrNotFound if there is none.
func (s *Service) SetNotes(ctx context.Context, userID, itemID uuid.UUID, notes string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE items SET notes = $3, updated_at = now() WHERE id = $1 AND user_id = $2`, itemID, userID, notes)
	if err != nil {
		return fmt.Errorf("set notes: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
