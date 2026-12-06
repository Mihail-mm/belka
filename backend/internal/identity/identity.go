// Package identity registers users and resolves them from external identities (Telegram).
package identity

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

const providerTelegram = "telegram"

// Errors returned by Service.
var (
	ErrNotFound          = errors.New("user not found")
	ErrAlreadyRegistered = errors.New("user already registered")
)

// User is a registered user.
type User struct {
	ID       uuid.UUID
	Locale   i18n.Locale
	Timezone string
}

// Scheduler delivers reminders; it is woken up when a user's rituals are scheduled.
type Scheduler interface{ Wake() }

// Service registers and finds users.
type Service struct {
	pool      *pgxpool.Pool
	scheduler Scheduler
}

// NewService returns a Service backed by pool that wakes scheduler when rituals are scheduled.
func NewService(pool *pgxpool.Pool, scheduler Scheduler) *Service {
	return &Service{pool: pool, scheduler: scheduler}
}

// FindByTelegramID returns the user linked to a Telegram account, or ErrNotFound.
func (s *Service) FindByTelegramID(ctx context.Context, telegramID int64) (User, error) {
	var (
		u      User
		locale string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.locale, u.timezone
		FROM user_identities i
		JOIN users u ON u.id = i.user_id
		WHERE i.provider = $1 AND i.external_id = $2`,
		providerTelegram, telegramKey(telegramID),
	).Scan(&u.ID, &locale, &u.Timezone)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("find user by telegram id: %w", err)
	}
	u.Locale = i18n.Locale(locale)
	return u, nil
}

// RegisterTelegram creates a user linked to a Telegram account, with default
// settings, default contexts named in the chosen locale and scheduled rituals.
// Returns ErrAlreadyRegistered if the Telegram account is already linked.
func (s *Service) RegisterTelegram(ctx context.Context, telegramID int64, locale i18n.Locale) (User, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return User{}, err
	}
	u := User{ID: id, Locale: locale}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO users (id, locale) VALUES ($1, $2) RETURNING timezone`,
			u.ID, string(locale),
		).Scan(&u.Timezone); err != nil {
			return fmt.Errorf("insert user: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO user_identities (provider, external_id, user_id) VALUES ($1, $2, $3)`,
			providerTelegram, telegramKey(telegramID), u.ID,
		); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
				return ErrAlreadyRegistered
			}
			return fmt.Errorf("insert identity: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_settings (user_id) VALUES ($1)`, u.ID); err != nil {
			return fmt.Errorf("insert settings: %w", err)
		}
		for i, key := range i18n.DefaultContexts {
			ctxID, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO contexts (id, user_id, name, position) VALUES ($1, $2, $3, $4)`,
				ctxID, u.ID, i18n.T(locale, key), i,
			); err != nil {
				return fmt.Errorf("insert context: %w", err)
			}
		}
		return rituals.Reschedule(ctx, tx, u.ID, time.Now())
	})
	if err != nil {
		return User{}, err
	}
	s.scheduler.Wake()
	return u, nil
}

// Unblock records that the user unblocked the bot: reminders are delivered again,
// and the rituals, which stopped when the bot was blocked, are scheduled anew.
// It does nothing if the user has not blocked the bot.
func (s *Service) Unblock(ctx context.Context, userID uuid.UUID) error {
	unblocked := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE users SET bot_blocked_at = NULL WHERE id = $1 AND bot_blocked_at IS NOT NULL`, userID)
		if err != nil {
			return fmt.Errorf("unblock user: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		unblocked = true
		return rituals.Reschedule(ctx, tx, userID, time.Now())
	})
	if err != nil {
		return err
	}
	if unblocked {
		s.scheduler.Wake()
	}
	return nil
}

func telegramKey(telegramID int64) string {
	return strconv.FormatInt(telegramID, 10)
}
