package gtd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// addFollowup schedules the follow-up of a waiting item: at 09:00 of the day its answer
// is expected, in the user's timezone.
func addFollowup(ctx context.Context, tx pgx.Tx, userID, itemID uuid.UUID) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO reminders (id, user_id, item_id, kind, fire_at)
		SELECT $1, i.user_id, i.id, 'waiting_followup',
		       ((i.waiting_expected_at AT TIME ZONE u.timezone)::date + time '09:00') AT TIME ZONE u.timezone
		FROM items i JOIN users u ON u.id = i.user_id
		WHERE i.id = $2 AND i.user_id = $3`,
		id, itemID, userID)
	if err != nil {
		return fmt.Errorf("add follow-up: %w", err)
	}
	return nil
}

// SetWaitingExpected moves the day the answer to an open waiting item is expected to
// expectedAt (a local midnight) and schedules its follow-up again, replacing a pending one.
// Returns ErrNotOpen if it is not an open waiting item.
func (s *Service) SetWaitingExpected(ctx context.Context, userID, itemID uuid.UUID, expectedAt time.Time) error {
	if expectedAt.IsZero() {
		return errors.New("set waiting expected: no date")
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE items SET waiting_expected_at = $3, updated_at = now()
			WHERE id = $1 AND user_id = $2 AND list = 'waiting' AND completed_at IS NULL`,
			itemID, userID, expectedAt)
		if err != nil {
			return fmt.Errorf("set waiting expected: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotOpen
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM reminders
			WHERE item_id = $1 AND user_id = $2 AND kind = 'waiting_followup' AND sent_at IS NULL`,
			itemID, userID,
		); err != nil {
			return fmt.Errorf("cancel follow-up: %w", err)
		}
		return addFollowup(ctx, tx, userID, itemID)
	})
	if err != nil {
		return err
	}
	s.scheduler.Wake() // after commit: the scheduler must see the new reminder
	return nil
}
