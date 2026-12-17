package gtd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrCommentNotFound is returned for a comment that is not on one of the user's items.
var ErrCommentNotFound = errors.New("comment not found")

// Comment is a dated note on an item.
type Comment struct {
	ID        uuid.UUID
	Body      string
	CreatedAt time.Time
	EditedAt  *time.Time // nil if the comment was never changed
}

const commentColumns = `c.id, c.body, c.created_at, c.edited_at`

func scanComment(row pgx.Row) (Comment, error) {
	var c Comment
	err := row.Scan(&c.ID, &c.Body, &c.CreatedAt, &c.EditedAt)
	return c, err
}

// Comments returns the comments on one of the user's items, oldest first.
func (s *Service) Comments(ctx context.Context, userID, itemID uuid.UUID) ([]Comment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+commentColumns+` FROM item_comments c
		JOIN items i ON i.id = c.item_id
		WHERE c.item_id = $1 AND i.user_id = $2
		ORDER BY c.created_at, c.id`, itemID, userID)
	if err != nil {
		return nil, fmt.Errorf("comments: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Comment, error) { return scanComment(row) })
}

// AddComment comments on one of the user's items; ErrNotFound if there is none.
func (s *Service) AddComment(ctx context.Context, userID, itemID uuid.UUID, body string) (Comment, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return Comment{}, ErrEmptyContent
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Comment{}, err
	}
	c, err := scanComment(s.pool.QueryRow(ctx, `
		INSERT INTO item_comments AS c (id, item_id, body)
		SELECT $1, i.id, $4 FROM items i WHERE i.id = $2 AND i.user_id = $3
		RETURNING `+commentColumns, id, itemID, userID, body))
	if errors.Is(err, pgx.ErrNoRows) {
		return Comment{}, ErrNotFound
	}
	if err != nil {
		return Comment{}, fmt.Errorf("add comment: %w", err)
	}
	return c, nil
}

// EditComment replaces the text of one of the user's comments.
func (s *Service) EditComment(ctx context.Context, userID, commentID uuid.UUID, body string) (Comment, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return Comment{}, ErrEmptyContent
	}
	c, err := scanComment(s.pool.QueryRow(ctx, `
		UPDATE item_comments c SET body = $3, edited_at = now()
		FROM items i
		WHERE c.id = $1 AND i.id = c.item_id AND i.user_id = $2
		RETURNING `+commentColumns, commentID, userID, body))
	if errors.Is(err, pgx.ErrNoRows) {
		return Comment{}, ErrCommentNotFound
	}
	if err != nil {
		return Comment{}, fmt.Errorf("edit comment: %w", err)
	}
	return c, nil
}

// DeleteComment deletes one of the user's comments.
func (s *Service) DeleteComment(ctx context.Context, userID, commentID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM item_comments c USING items i
		WHERE c.id = $1 AND i.id = c.item_id AND i.user_id = $2`, commentID, userID)
	if err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrCommentNotFound
	}
	return nil
}
