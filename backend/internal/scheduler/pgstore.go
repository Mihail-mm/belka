package scheduler

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

// PGStore keeps reminders in Postgres.
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore returns a store backed by pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

// deliverable selects the reminders the scheduler sends: unsent item and ritual reminders
// of Telegram users who have not blocked the bot. NextFireAt and Due must agree on it, or
// the scheduler would wake up for a reminder it never gets.
const deliverable = `
	FROM reminders r
	JOIN users u ON u.id = r.user_id
	JOIN user_identities ui ON ui.user_id = r.user_id AND ui.provider = 'telegram'
	LEFT JOIN items i ON i.id = r.item_id AND i.user_id = r.user_id
	WHERE r.sent_at IS NULL AND r.kind IN ('item_due', 'waiting_followup', 'daily_review', 'weekly_review', 'morning_agenda', 'evening_agenda')
	  AND u.bot_blocked_at IS NULL`

// NextFireAt implements Store.
func (s *PGStore) NextFireAt(ctx context.Context) (time.Time, bool, error) {
	var at *time.Time
	if err := s.pool.QueryRow(ctx, `SELECT min(r.fire_at)`+deliverable).Scan(&at); err != nil {
		return time.Time{}, false, fmt.Errorf("next reminder: %w", err)
	}
	if at == nil {
		return time.Time{}, false, nil
	}
	return *at, true, nil
}

// Due implements Store.
func (s *PGStore) Due(ctx context.Context, now time.Time, limit int) ([]Reminder, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.kind, ui.external_id, u.locale, u.timezone,
		       i.id, i.content, i.due_at, coalesce(i.due_all_day, false), i.google_calendar IS NOT DISTINCT FROM 'primary',
		       coalesce(i.waiting_for, ''), i.waiting_expected_at,
		       coalesce(i.google_meeting_url, ''), coalesce(i.google_location, ''),
		       CASE WHEN r.kind = 'daily_review' THEN
		           (SELECT count(*) FROM items x
		            WHERE x.user_id = r.user_id AND x.list = 'inbox' AND x.completed_at IS NULL)
		       ELSE 0 END,
		       (SELECT coalesce(array_agg(m.kind ORDER BY m.message_id), '{}') FROM item_media m WHERE m.item_id = i.id),
		       (SELECT coalesce(array_agg(m.file_id ORDER BY m.message_id), '{}') FROM item_media m WHERE m.item_id = i.id)`+
		deliverable+` AND r.fire_at <= $1
		ORDER BY r.fire_at, r.id
		LIMIT $2`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("due reminders: %w", err)
	}
	reminders, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Reminder, error) {
		var (
			r          Reminder
			telegramID string
			locale     string
			itemID     *uuid.UUID
			content    *string
			dueAt      *time.Time
			expectedAt *time.Time
			mediaKinds []string
			mediaFiles []string
		)
		if err := row.Scan(&r.ID, &r.Kind, &telegramID, &locale, &r.Timezone,
			&itemID, &content, &dueAt, &r.DueAllDay, &r.ReadOnly, &r.WaitingFor, &expectedAt,
			&r.MeetingURL, &r.Location, &r.InboxCount,
			&mediaKinds, &mediaFiles); err != nil {
			return Reminder{}, err
		}
		for i, kind := range mediaKinds {
			r.Media = append(r.Media, gtd.Media{Kind: kind, FileID: mediaFiles[i]})
		}
		if itemID != nil {
			r.ItemID, r.ItemContent = *itemID, *content
		}
		if dueAt != nil {
			r.DueAt = *dueAt
		}
		if expectedAt != nil {
			r.WaitingExpectedAt = *expectedAt
		}
		r.Locale = i18n.Locale(locale)
		id, err := strconv.ParseInt(telegramID, 10, 64)
		if err != nil {
			return Reminder{}, fmt.Errorf("telegram id %q: %w", telegramID, err)
		}
		r.TelegramID = id
		return r, nil
	})
	if err != nil {
		return nil, fmt.Errorf("due reminders: %w", err)
	}
	return reminders, nil
}

// MarkSent implements Store.
func (s *PGStore) MarkSent(ctx context.Context, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			userID uuid.UUID
			kind   string
		)
		err := tx.QueryRow(ctx, `
			UPDATE reminders SET sent_at = now()
			WHERE id = $1 AND sent_at IS NULL
			RETURNING user_id, kind`, id,
		).Scan(&userID, &kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // replaced meanwhile (settings changed): the new one is pending
		}
		if err != nil {
			return fmt.Errorf("mark reminder sent: %w", err)
		}
		if rituals.IsRitual(kind) {
			return rituals.RescheduleKind(ctx, tx, userID, kind, time.Now())
		}
		return nil
	})
}

// MarkBlocked implements Store.
func (s *PGStore) MarkBlocked(ctx context.Context, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE users SET bot_blocked_at = now()
			WHERE id = (SELECT user_id FROM reminders WHERE id = $1)`, id); err != nil {
			return fmt.Errorf("mark user blocked: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE reminders SET sent_at = now() WHERE id = $1`, id); err != nil {
			return fmt.Errorf("mark reminder sent: %w", err)
		}
		return nil
	})
}

// Postpone implements Store.
func (s *PGStore) Postpone(ctx context.Context, id uuid.UUID, until time.Time) error {
	if _, err := s.pool.Exec(ctx, `UPDATE reminders SET fire_at = $2 WHERE id = $1`, id, until); err != nil {
		return fmt.Errorf("postpone reminder: %w", err)
	}
	return nil
}
