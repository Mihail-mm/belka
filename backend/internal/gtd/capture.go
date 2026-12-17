// Package gtd holds the GTD lists: items, projects and contexts.
package gtd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrEmptyContent is returned when there is nothing to capture.
var ErrEmptyContent = errors.New("content is empty")

// Scheduler delivers reminders; it is woken up when one is added, as it may be the nearest.
type Scheduler interface{ Wake() }

// Service manages a user's GTD items.
type Service struct {
	pool      *pgxpool.Pool
	scheduler Scheduler
}

// NewService returns a Service backed by pool that wakes scheduler on new reminders.
func NewService(pool *pgxpool.Pool, scheduler Scheduler) *Service {
	return &Service{pool: pool, scheduler: scheduler}
}

// CaptureText puts a text item into the user's Inbox and returns its ID.
func (s *Service) CaptureText(ctx context.Context, userID uuid.UUID, content string) (uuid.UUID, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return uuid.Nil, ErrEmptyContent
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO items (id, user_id, list, content, source) VALUES ($1, $2, 'inbox', $3, 'text')`,
			id, userID, content,
		); err != nil {
			return fmt.Errorf("insert item: %w", err)
		}
		return tagFromText(ctx, tx, id, content)
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}
