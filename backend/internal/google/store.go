package google

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

// PGStore keeps sign-in states and accounts in Postgres.
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore returns a store backed by pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

// SaveState implements Store. Expired states of all users are removed on the way.
func (s *PGStore) SaveState(ctx context.Context, state string, userID uuid.UUID, expiresAt time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM google_oauth_states WHERE expires_at < now()`); err != nil {
			return fmt.Errorf("delete expired sign-in states: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO google_oauth_states (state, user_id, expires_at) VALUES ($1, $2, $3)
			ON CONFLICT (user_id) DO UPDATE SET state = excluded.state, expires_at = excluded.expires_at`,
			state, userID, expiresAt,
		); err != nil {
			return fmt.Errorf("save sign-in state: %w", err)
		}
		return nil
	})
}

// DeleteState implements Store.
func (s *PGStore) DeleteState(ctx context.Context, state string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM google_oauth_states WHERE state = $1`, state); err != nil {
		return fmt.Errorf("delete sign-in state: %w", err)
	}
	return nil
}

// TakeState implements Store.
func (s *PGStore) TakeState(ctx context.Context, state string, now time.Time) (Owner, error) {
	var (
		o          Owner
		expiresAt  time.Time
		telegramID string
		locale     string
	)
	err := s.pool.QueryRow(ctx, `
		DELETE FROM google_oauth_states s
		USING users u, user_identities ui
		WHERE s.state = $1 AND u.id = s.user_id AND ui.user_id = s.user_id AND ui.provider = 'telegram'
		RETURNING s.user_id, s.expires_at, ui.external_id, u.locale, u.timezone`, state,
	).Scan(&o.UserID, &expiresAt, &telegramID, &locale, &o.Timezone)
	if errors.Is(err, pgx.ErrNoRows) {
		return Owner{}, ErrStateNotFound
	}
	if err != nil {
		return Owner{}, fmt.Errorf("take sign-in state: %w", err)
	}
	if !now.Before(expiresAt) {
		return Owner{}, ErrStateNotFound
	}
	o.TelegramID, err = strconv.ParseInt(telegramID, 10, 64)
	if err != nil {
		return Owner{}, fmt.Errorf("telegram id %q: %w", telegramID, err)
	}
	o.Locale = i18n.Locale(locale)
	return o, nil
}

// SaveAccount implements Store.
func (s *PGStore) SaveAccount(ctx context.Context, userID uuid.UUID, sealedToken []byte, calendarID string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO google_accounts (user_id, refresh_token, calendar_id) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO NOTHING`,
		userID, sealedToken, calendarID)
	if err != nil {
		return false, fmt.Errorf("save google account: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// SealedToken implements Store.
func (s *PGStore) SealedToken(ctx context.Context, userID uuid.UUID) ([]byte, error) {
	var sealed []byte
	err := s.pool.QueryRow(ctx, `SELECT refresh_token FROM google_accounts WHERE user_id = $1`, userID).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotConnected
	}
	if err != nil {
		return nil, fmt.Errorf("load google account: %w", err)
	}
	return sealed, nil
}

// Connected implements Store.
func (s *PGStore) Connected(ctx context.Context, userID uuid.UUID) (bool, error) {
	var connected bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM google_accounts WHERE user_id = $1)`, userID).Scan(&connected)
	if err != nil {
		return false, fmt.Errorf("check google account: %w", err)
	}
	return connected, nil
}

// DeleteAccount implements Store.
func (s *PGStore) DeleteAccount(ctx context.Context, userID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM google_accounts WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("delete google account: %w", err)
	}
	return nil
}
