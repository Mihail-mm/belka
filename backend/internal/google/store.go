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

// Account implements Store.
func (s *PGStore) Account(ctx context.Context, userID uuid.UUID) (Account, error) {
	var a Account
	err := s.pool.QueryRow(ctx,
		`SELECT id, calendar_id, refresh_token FROM google_accounts WHERE user_id = $1`, userID,
	).Scan(&a.ID, &a.CalendarID, &a.SealedToken)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotConnected
	}
	if err != nil {
		return Account{}, fmt.Errorf("load google account: %w", err)
	}
	return a, nil
}

// DeleteAccount implements Store. The copies of the main calendar's events go away,
// and the user's calendar items lose their sync state: a later connection has a new
// «Belka» calendar, and the open items go there under their own IDs, including those
// first created in Google.
func (s *PGStore) DeleteAccount(ctx context.Context, userID, accountID uuid.UUID) (bool, error) {
	var deleted bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM google_accounts WHERE user_id = $1 AND id = $2`, userID, accountID)
		if err != nil {
			return fmt.Errorf("delete google account: %w", err)
		}
		deleted = tag.RowsAffected() == 1
		if !deleted {
			return nil
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM items WHERE user_id = $1 AND google_calendar = 'primary'`, userID,
		); err != nil {
			return fmt.Errorf("delete copies of google events: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE items
			SET google_push_attempts = 0,
			    google_push_at = CASE WHEN completed_at IS NULL THEN now() END,
			    google_event_id = replace(id::text, '-', ''),
			    google_synced_at = NULL
			WHERE user_id = $1 AND list = 'calendar'`, userID,
		); err != nil {
			return fmt.Errorf("reset google sync of items: %w", err)
		}
		// The calendar stays in Google after a disconnect, so a pending deletion is moot.
		if _, err := tx.Exec(ctx, `
			UPDATE items SET google_event_id = NULL, google_calendar = NULL, google_push_at = NULL
			WHERE user_id = $1 AND list <> 'calendar' AND google_calendar = 'belka'`, userID,
		); err != nil {
			return fmt.Errorf("forget events of items moved out of the calendar: %w", err)
		}
		return nil
	})
	return deleted, err
}

// ClaimPush implements PushQueue: the item due earliest, leased for pushLease so a
// crashed push is retried.
func (s *PGStore) ClaimPush(ctx context.Context) (PushJob, error) {
	var (
		j          PushJob
		telegramID string
		locale     string
		dueAt      *time.Time // NULL once the item left the calendar
	)
	err := s.pool.QueryRow(ctx, `
		UPDATE items i SET google_push_at = now() + make_interval(secs => $1)
		FROM google_accounts a, users u, user_identities ui
		WHERE i.id = (
		        SELECT i.id FROM items i JOIN google_accounts a ON a.user_id = i.user_id
		        WHERE i.google_push_at <= now() AND i.google_calendar = 'belka'
		        ORDER BY i.google_push_at LIMIT 1
		        FOR UPDATE OF i SKIP LOCKED)
		  AND a.user_id = i.user_id AND u.id = i.user_id
		  AND ui.user_id = i.user_id AND ui.provider = 'telegram'
		RETURNING i.id, i.user_id, ui.external_id, u.locale, u.timezone,
		          i.content, i.due_at, i.due_all_day, i.completed_at IS NOT NULL, i.list <> 'calendar',
		          i.google_push_attempts, i.updated_at, i.google_event_id, a.id, a.calendar_id, a.refresh_token`,
		pushLease.Seconds(),
	).Scan(&j.ItemID, &j.UserID, &telegramID, &locale, &j.Timezone,
		&j.Content, &dueAt, &j.AllDay, &j.Completed, &j.Removed,
		&j.Attempts, &j.Version, &j.EventID, &j.AccountID, &j.CalendarID, &j.SealedToken)
	if errors.Is(err, pgx.ErrNoRows) {
		return PushJob{}, ErrNoPushJob
	}
	if err != nil {
		return PushJob{}, fmt.Errorf("claim google push: %w", err)
	}
	if dueAt != nil {
		j.DueAt = *dueAt
	}
	j.TelegramID, err = strconv.ParseInt(telegramID, 10, 64)
	if err != nil {
		return PushJob{}, fmt.Errorf("telegram id %q: %w", telegramID, err)
	}
	j.Locale = i18n.Locale(locale)
	return j, nil
}

// stillConnected limits FinishPush and RetryPush to a job whose connection still
// exists. A push that ends after a disconnect must not overwrite the reset done by
// DeleteAccount: the item has to go to the next connection's calendar. Both take
// the item's row lock, so the reset always comes last.
const stillConnected = ` AND EXISTS (SELECT 1 FROM google_accounts a WHERE a.user_id = items.user_id AND a.id = $2)`

// FinishPush implements PushQueue. An item changed during the push is due again.
// An item whose event was deleted forgets it, unless it is back in the calendar.
func (s *PGStore) FinishPush(ctx context.Context, j PushJob) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE items
		SET google_push_at = CASE WHEN updated_at = $3 THEN NULL ELSE now() END,
		    google_push_attempts = 0,
		    google_synced_at = now(),
		    google_event_id = CASE WHEN $4 AND list <> 'calendar' THEN NULL ELSE google_event_id END,
		    google_calendar = CASE WHEN $4 AND list <> 'calendar' THEN NULL ELSE google_calendar END
		WHERE id = $1`+stillConnected, j.ItemID, j.AccountID, j.Version, j.Removed)
	if err != nil {
		return fmt.Errorf("finish google push: %w", err)
	}
	return nil
}

// RetryPush implements PushQueue.
func (s *PGStore) RetryPush(ctx context.Context, j PushJob, retryAt time.Time) error {
	if _, err := s.pool.Exec(ctx, `
		UPDATE items SET google_push_at = $3, google_push_attempts = google_push_attempts + 1
		WHERE id = $1`+stillConnected, j.ItemID, j.AccountID, retryAt,
	); err != nil {
		return fmt.Errorf("retry google push: %w", err)
	}
	return nil
}
