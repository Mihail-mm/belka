// Package gtd holds the GTD lists: items, projects and contexts.
package gtd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrEmptyContent is returned when there is nothing to capture.
var ErrEmptyContent = errors.New("content is empty")

// Service manages a user's GTD items.
type Service struct {
	pool *pgxpool.Pool
}

// NewService returns a Service backed by pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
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
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO items (id, user_id, list, content, source) VALUES ($1, $2, 'inbox', $3, 'text')`,
		id, userID, content,
	); err != nil {
		return uuid.Nil, fmt.Errorf("insert item: %w", err)
	}
	return id, nil
}
