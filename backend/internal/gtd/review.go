package gtd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Errors of the weekly review operations.
var (
	ErrProjectNotFound     = errors.New("active project not found")
	ErrProjectHasOpenItems = errors.New("project has open items")
)

// Count returns the number of open items in list.
func (s *Service) Count(ctx context.Context, userID uuid.UUID, list List) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM items WHERE user_id = $1 AND list = $2 AND completed_at IS NULL`, userID, list,
	).Scan(&n); err != nil {
		return 0, fmt.Errorf("count %s: %w", list, err)
	}
	return n, nil
}

// ActiveProjectCount returns the number of active projects.
func (s *Service) ActiveProjectCount(ctx context.Context, userID uuid.UUID) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM projects WHERE user_id = $1 AND status = 'active'`, userID,
	).Scan(&n); err != nil {
		return 0, fmt.Errorf("count projects: %w", err)
	}
	return n, nil
}

// AddProjectStep adds the next action stepID to an active project. Adding stepID again
// (a repeated button press) changes nothing. Returns ErrProjectNotFound or
// ErrContextNotFound if either is gone.
func (s *Service) AddProjectStep(ctx context.Context, userID, projectID, stepID uuid.UUID, content string, contextID uuid.UUID) error {
	content = strings.TrimSpace(content)
	if content == "" {
		return ErrEmptyContent
	}
	if stepID == uuid.Nil {
		return errors.New("add project step: no step ID")
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockActiveProject(ctx, tx, userID, projectID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO items (id, user_id, list, content, source, project_id, context_id)
			VALUES ($1, $2, 'next', $3, 'text', $4, $5)
			ON CONFLICT (id) DO NOTHING`,
			stepID, userID, content, projectID, contextID)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation: the context was deleted
			return ErrContextNotFound
		}
		if err != nil {
			return fmt.Errorf("insert project step: %w", err)
		}
		return nil
	})
}

// CompleteProject marks an active project done. Returns ErrProjectHasOpenItems while
// any of its steps is open, ErrProjectNotFound if it is not an active project.
func (s *Service) CompleteProject(ctx context.Context, userID, projectID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockActiveProject(ctx, tx, userID, projectID); err != nil {
			return err
		}
		var open bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM items
			               WHERE project_id = $1 AND user_id = $2 AND completed_at IS NULL
			                 AND list IN ('next', 'waiting', 'calendar'))`, projectID, userID,
		).Scan(&open); err != nil {
			return fmt.Errorf("check project steps: %w", err)
		}
		if open {
			return ErrProjectHasOpenItems
		}
		if _, err := tx.Exec(ctx, `
			UPDATE projects SET status = 'done', completed_at = now(), updated_at = now()
			WHERE id = $1 AND user_id = $2`, projectID, userID,
		); err != nil {
			return fmt.Errorf("complete project: %w", err)
		}
		return nil
	})
}

func lockActiveProject(ctx context.Context, tx pgx.Tx, userID, projectID uuid.UUID) error {
	var id uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT id FROM projects WHERE id = $1 AND user_id = $2 AND status = 'active' FOR UPDATE`, projectID, userID,
	).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrProjectNotFound
	}
	if err != nil {
		return fmt.Errorf("lock project: %w", err)
	}
	return nil
}

// ReconsiderSomeday moves an open Someday/Maybe item to the Inbox (to clarify it again)
// or to the trash. Returns ErrNotOpen if it is not an open Someday/Maybe item.
func (s *Service) ReconsiderSomeday(ctx context.Context, userID, itemID uuid.UUID, to List) error {
	if to != ListInbox && to != ListTrash {
		return fmt.Errorf("someday items go to the inbox or the trash, not %q", to)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE items SET list = $3, trashed_at = CASE WHEN $3 = 'trash' THEN now() END, updated_at = now()
		WHERE id = $1 AND user_id = $2 AND list = 'someday' AND completed_at IS NULL`, itemID, userID, to)
	if err != nil {
		return fmt.Errorf("move someday item: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotOpen
	}
	return nil
}

// CompleteReview records the finished weekly review reviewID. Recording the same
// review again (a repeated button press) changes nothing.
func (s *Service) CompleteReview(ctx context.Context, userID, reviewID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO reviews (id, user_id, kind) VALUES ($1, $2, 'weekly')
		ON CONFLICT (id) DO NOTHING`, reviewID, userID,
	); err != nil {
		return fmt.Errorf("record review: %w", err)
	}
	return nil
}

// ReviewFinished reports whether the weekly review reviewID is recorded as finished.
func (s *Service) ReviewFinished(ctx context.Context, userID, reviewID uuid.UUID) (bool, error) {
	var finished bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM reviews WHERE id = $1 AND user_id = $2)`, reviewID, userID,
	).Scan(&finished); err != nil {
		return false, fmt.Errorf("check review: %w", err)
	}
	return finished, nil
}

// LastReview returns when the last weekly review was finished; ok is false if never.
func (s *Service) LastReview(ctx context.Context, userID uuid.UUID) (at time.Time, ok bool, err error) {
	var last *time.Time
	if err := s.pool.QueryRow(ctx,
		`SELECT max(completed_at) FROM reviews WHERE user_id = $1 AND kind = 'weekly'`, userID,
	).Scan(&last); err != nil {
		return time.Time{}, false, fmt.Errorf("last review: %w", err)
	}
	if last == nil {
		return time.Time{}, false, nil
	}
	return *last, true, nil
}
