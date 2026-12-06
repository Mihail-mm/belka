package gtd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// MaxContexts bounds a user's contexts, so that a choice of contexts fits on screen.
const MaxContexts = 20

const maxContextName = 64 // runes, as in the contexts.name CHECK

// Context errors.
var (
	ErrContextNotFound  = errors.New("context not found")
	ErrContextName      = errors.New("context name must be 1 to 64 characters")
	ErrContextNameTaken = errors.New("context name is taken")
	ErrContextInUse     = errors.New("context is used by open next actions")
	ErrLastContext      = errors.New("the last context cannot be deleted")
	ErrTooManyContexts  = errors.New("too many contexts")
)

// Context returns one of the user's contexts, or ErrContextNotFound.
func (s *Service) Context(ctx context.Context, userID, contextID uuid.UUID) (Context, error) {
	c := Context{ID: contextID}
	err := s.pool.QueryRow(ctx,
		`SELECT name FROM contexts WHERE id = $1 AND user_id = $2`, contextID, userID,
	).Scan(&c.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return Context{}, ErrContextNotFound
	}
	if err != nil {
		return Context{}, fmt.Errorf("get context: %w", err)
	}
	return c, nil
}

// AddContext adds a context after the existing ones.
func (s *Service) AddContext(ctx context.Context, userID uuid.UUID, name string) (Context, error) {
	name, err := contextName(name)
	if err != nil {
		return Context{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Context{}, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		count, last, err := lockContexts(ctx, tx, userID)
		if err != nil {
			return err
		}
		if count >= MaxContexts {
			return ErrTooManyContexts
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO contexts (id, user_id, name, position) VALUES ($1, $2, $3, $4)`,
			id, userID, name, last+1)
		return nameTaken(err)
	})
	if err != nil {
		return Context{}, err
	}
	return Context{ID: id, Name: name}, nil
}

// RenameContext renames one of the user's contexts.
func (s *Service) RenameContext(ctx context.Context, userID, contextID uuid.UUID, name string) error {
	name, err := contextName(name)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE contexts SET name = $3 WHERE id = $1 AND user_id = $2`, contextID, userID, name)
	if err := nameTaken(err); err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrContextNotFound
	}
	return nil
}

// DeleteContext deletes a context no open next action uses. Completed actions keep
// their history without it. The last context cannot be deleted: clarifying needs one.
func (s *Service) DeleteContext(ctx context.Context, userID, contextID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		count, _, err := lockContexts(ctx, tx, userID)
		if err != nil {
			return err
		}
		var inUse bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM items
			               WHERE context_id = $1 AND user_id = $2 AND completed_at IS NULL)`,
			contextID, userID,
		).Scan(&inUse); err != nil {
			return fmt.Errorf("check context use: %w", err)
		}
		if inUse {
			return ErrContextInUse
		}
		tag, err := tx.Exec(ctx, `DELETE FROM contexts WHERE id = $1 AND user_id = $2`, contextID, userID)
		if err != nil {
			return fmt.Errorf("delete context: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrContextNotFound
		}
		if count == 1 {
			return ErrLastContext // rolls the deletion back
		}
		return nil
	})
}

// lockContexts locks the user's contexts against concurrent changes and returns
// their number and the highest position.
func lockContexts(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (count, lastPosition int, err error) {
	rows, err := tx.Query(ctx, `SELECT position FROM contexts WHERE user_id = $1 FOR UPDATE`, userID)
	if err != nil {
		return 0, 0, fmt.Errorf("lock contexts: %w", err)
	}
	positions, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return 0, 0, fmt.Errorf("lock contexts: %w", err)
	}
	for _, p := range positions {
		lastPosition = max(lastPosition, p)
	}
	return len(positions), lastPosition, nil
}

func contextName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > maxContextName {
		return "", ErrContextName
	}
	return name, nil
}

// nameTaken maps a violation of the unique (user_id, lower(name)) index to ErrContextNameTaken.
func nameTaken(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrContextNameTaken
	}
	if err != nil {
		return fmt.Errorf("save context: %w", err)
	}
	return nil
}
