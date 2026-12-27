// Package settings changes a user's preferences: language, timezone and ritual times.
package settings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

// ErrUnknownTimezone is returned for a name that is not an IANA timezone (e.g. "Europe/Moscow").
var ErrUnknownTimezone = errors.New("unknown timezone")

// Scheduler delivers reminders; it is woken up when their times change.
type Scheduler interface{ Wake() }

// Service changes user settings.
type Service struct {
	pool      *pgxpool.Pool
	scheduler Scheduler
}

// NewService returns a Service backed by pool that wakes scheduler when reminders move.
func NewService(pool *pgxpool.Pool, scheduler Scheduler) *Service {
	return &Service{pool: pool, scheduler: scheduler}
}

// SetLocale changes the user's language.
func (s *Service) SetLocale(ctx context.Context, userID uuid.UUID, locale i18n.Locale) error {
	if _, err := s.pool.Exec(ctx, `UPDATE users SET locale = $2 WHERE id = $1`, userID, string(locale)); err != nil {
		return fmt.Errorf("set locale: %w", err)
	}
	return nil
}

// SetTimezone changes the user's timezone. Timed calendar items keep their moment;
// open all-day items keep their date, so they move to that date's midnight in the new
// timezone, and their pending reminders to 09:00 of it. So do the expected days of
// open waiting items and their follow-ups. Rituals keep their local time.
func (s *Service) SetTimezone(ctx context.Context, userID uuid.UUID, timezone string) error {
	if timezone == "" || timezone == "Local" {
		return ErrUnknownTimezone
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return ErrUnknownTimezone
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var old string
		if err := tx.QueryRow(ctx,
			`SELECT timezone FROM users WHERE id = $1 FOR UPDATE`, userID,
		).Scan(&old); err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET timezone = $2 WHERE id = $1`, userID, timezone); err != nil {
			return fmt.Errorf("set timezone: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE items
			SET due_at = ((due_at AT TIME ZONE $2)::date)::timestamp AT TIME ZONE $3, updated_at = now()
			WHERE user_id = $1 AND list = 'calendar' AND due_all_day AND completed_at IS NULL`,
			userID, old, timezone,
		); err != nil {
			return fmt.Errorf("move all-day items: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE items SET recurrence_time = NULL,
			    recurrence_day = CASE WHEN recurrence = 'monthly'
			        AND (due_at AT TIME ZONE $2)::date <> (due_at AT TIME ZONE $3)::date
			        THEN extract(day FROM due_at AT TIME ZONE $3)::smallint ELSE recurrence_day END
			WHERE user_id = $1 AND list = 'calendar' AND completed_at IS NULL
			  AND NOT due_all_day AND recurrence <> '' AND $2::text <> $3::text`,
			userID, old, timezone,
		); err != nil {
			return fmt.Errorf("move recurrence anchors: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE reminders r
			SET fire_at = ((i.due_at AT TIME ZONE $2)::date + time '09:00') AT TIME ZONE $2
			FROM items i
			WHERE r.item_id = i.id AND r.user_id = $1 AND i.user_id = $1
			  AND r.kind = 'item_due' AND r.sent_at IS NULL AND i.due_all_day`,
			userID, timezone,
		); err != nil {
			return fmt.Errorf("move reminders: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE items
			SET waiting_expected_at = ((waiting_expected_at AT TIME ZONE $2)::date)::timestamp AT TIME ZONE $3, updated_at = now()
			WHERE user_id = $1 AND list = 'waiting' AND waiting_expected_at IS NOT NULL AND completed_at IS NULL`,
			userID, old, timezone,
		); err != nil {
			return fmt.Errorf("move expected days: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE reminders r
			SET fire_at = ((i.waiting_expected_at AT TIME ZONE $2)::date + time '09:00') AT TIME ZONE $2
			FROM items i
			WHERE r.item_id = i.id AND r.user_id = $1 AND i.user_id = $1
			  AND r.kind = 'waiting_followup' AND r.sent_at IS NULL`,
			userID, timezone,
		); err != nil {
			return fmt.Errorf("move follow-ups: %w", err)
		}
		return rituals.Reschedule(ctx, tx, userID, time.Now())
	})
	if err != nil {
		return err
	}
	s.scheduler.Wake() // a reminder may now be due earlier
	return nil
}

// Rituals returns the user's ritual schedule.
func (s *Service) Rituals(ctx context.Context, userID uuid.UUID) (rituals.Schedule, error) {
	var sched rituals.Schedule
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		sched, err = rituals.Load(ctx, tx, userID)
		return err
	})
	return sched, err
}

// ChangeRituals applies change to the user's ritual schedule, reschedules the rituals
// and returns the new schedule.
func (s *Service) ChangeRituals(ctx context.Context, userID uuid.UUID, change func(*rituals.Schedule)) (rituals.Schedule, error) {
	var sched rituals.Schedule
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		if sched, err = rituals.Load(ctx, tx, userID); err != nil {
			return err
		}
		change(&sched)
		if err := rituals.Save(ctx, tx, userID, sched); err != nil {
			return err
		}
		return rituals.Reschedule(ctx, tx, userID, time.Now())
	})
	if err != nil {
		return rituals.Schedule{}, err
	}
	s.scheduler.Wake()
	return sched, nil
}
