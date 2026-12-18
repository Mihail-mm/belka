package gtd

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Errors of the trash.
var (
	ErrNotInTrash = errors.New("item is not in the trash")
	// ErrPushPending: the item's Google event is not deleted yet; deleting the item now
	// would leave the event in Google.
	ErrPushPending = errors.New("the item's Google event is not deleted yet")
)

// Restore takes an item out of the trash back into the Inbox, to be clarified again.
// Returns ErrNotInTrash if the user has no such item in the trash.
func (s *Service) Restore(ctx context.Context, userID, itemID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var found bool
		err := tx.QueryRow(ctx,
			`SELECT true FROM items WHERE id = $1 AND user_id = $2 AND list = 'trash' FOR UPDATE`, itemID, userID,
		).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotInTrash
		}
		if err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		return resetToInbox(ctx, tx, userID, itemID, false)
	})
}

// DeleteForever deletes an item in the trash with its comments, tags and media links.
// Returns ErrNotInTrash if the user has no such item in the trash and ErrPushPending
// while its Google event waits to be deleted (only a connected Google account pushes).
func (s *Service) DeleteForever(ctx context.Context, userID, itemID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var pushPending bool
		err := tx.QueryRow(ctx, `
			SELECT google_push_at IS NOT NULL AND google_event_id IS NOT NULL
			       AND EXISTS (SELECT 1 FROM google_accounts a WHERE a.user_id = i.user_id)
			FROM items i
			WHERE i.id = $1 AND i.user_id = $2 AND i.list = 'trash'
			FOR UPDATE OF i`, itemID, userID,
		).Scan(&pushPending)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotInTrash
		}
		if err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		if pushPending {
			return ErrPushPending
		}
		if _, err := tx.Exec(ctx, `DELETE FROM items WHERE id = $1`, itemID); err != nil {
			return fmt.Errorf("delete item: %w", err)
		}
		return nil
	})
}
