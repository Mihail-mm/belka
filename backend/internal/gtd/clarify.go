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

var (
	// ErrNotInInbox is returned when clarifying an item that is no longer an open Inbox item
	// (already clarified, completed or deleted).
	ErrNotInInbox = errors.New("item is not in the inbox")
	// ErrReadOnly is returned when moving an event of the user's main Google calendar.
	ErrReadOnly = errors.New("item is read-only")
)

// Decision is the outcome of clarifying one Inbox item.
type Decision interface{ isDecision() }

// Decisions — one per leaf of the clarify flow (docs/design/uml.md §3).
type (
	// Trash means not actionable and not useful.
	Trash struct{}
	// Note means not actionable but useful later.
	Note struct{}
	// Someday means actionable, but not now and without a fixed date.
	Someday struct{}
	// DoneNow is the 2-minute rule: done right away.
	DoneNow struct{}
	// Next is a single next action in a context.
	Next struct{ ContextID uuid.UUID }
	// Waiting means delegated to someone. ExpectedAt is the local midnight of the day
	// the answer is expected, zero if there is none; its follow-up reminder comes at
	// 09:00 of that day.
	Waiting struct {
		For        string
		ExpectedAt time.Time
	}
	// Calendar is bound to a fixed date (AllDay) or date and time.
	Calendar struct {
		DueAt      time.Time
		AllDay     bool
		Recurrence string
	}
	// Inbox sends an item back to be clarified again; only Move takes it.
	Inbox struct{}
	// Project is multi-step. The item's content becomes the project title and
	// the item itself becomes the project's first step.
	Project struct {
		Outcome        string
		Plan           string
		FirstStep      string
		FirstContextID uuid.UUID
	}
)

func (Inbox) isDecision()    {}
func (Trash) isDecision()    {}
func (Note) isDecision()     {}
func (Someday) isDecision()  {}
func (DoneNow) isDecision()  {}
func (Next) isDecision()     {}
func (Waiting) isDecision()  {}
func (Calendar) isDecision() {}
func (Project) isDecision()  {}

// Clarify applies a decision to an open Inbox item in one transaction.
// Returns ErrNotInInbox if the item has already been clarified, ErrContextNotFound
// if the chosen context is not the user's (deleted meanwhile); then nothing changes.
func (s *Service) Clarify(ctx context.Context, userID, itemID uuid.UUID, d Decision) error {
	if _, ok := d.(Inbox); ok {
		return errors.New("an inbox item cannot be clarified into the inbox")
	}
	if err := validate(d); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var content string
		err := tx.QueryRow(ctx, `
			SELECT content FROM items
			WHERE id = $1 AND user_id = $2 AND list = 'inbox' AND completed_at IS NULL
			FOR UPDATE`, itemID, userID,
		).Scan(&content)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotInInbox
		}
		if err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		return apply(ctx, tx, userID, itemID, content, d)
	})
	if err != nil {
		return err
	}
	if addsReminder(d) {
		s.scheduler.Wake() // after commit: the scheduler must see the new reminder
	}
	return nil
}

// addsReminder reports whether applying d schedules a reminder.
func addsReminder(d Decision) bool {
	switch d := d.(type) {
	case Calendar:
		return true
	case Waiting:
		return !d.ExpectedAt.IsZero()
	default:
		return false
	}
}

// addDueReminder schedules the reminder of a calendar item: at its time, or at
// 09:00 of its day in the user's timezone for an all-day item.
func addDueReminder(ctx context.Context, tx pgx.Tx, userID, itemID uuid.UUID) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO reminders (id, user_id, item_id, kind, fire_at)
		SELECT $1, i.user_id, i.id, 'item_due',
		       CASE WHEN i.due_all_day
		            THEN ((i.due_at AT TIME ZONE u.timezone)::date + time '09:00') AT TIME ZONE u.timezone
		            ELSE i.due_at END
		FROM items i JOIN users u ON u.id = i.user_id
		WHERE i.id = $2 AND i.user_id = $3`,
		id, itemID, userID)
	if err != nil {
		return fmt.Errorf("add due reminder: %w", err)
	}
	return nil
}

func validate(d Decision) error {
	switch d := d.(type) {
	case Waiting:
		if strings.TrimSpace(d.For) == "" {
			return errors.New("waiting: who is required")
		}
	case Calendar:
		if !ValidRecurrence(d.Recurrence) {
			return errors.New("calendar: invalid recurrence")
		}
		if d.DueAt.IsZero() {
			return errors.New("calendar: due date is required")
		}
	case Project:
		if strings.TrimSpace(d.Outcome) == "" || strings.TrimSpace(d.FirstStep) == "" {
			return errors.New("project: outcome and first step are required")
		}
	}
	return nil
}

func apply(ctx context.Context, tx pgx.Tx, userID, itemID uuid.UUID, content string, d Decision) error {
	const where = ` WHERE id = $1 AND user_id = $2`
	var (
		sql  string
		args = []any{itemID, userID}
	)
	switch d := d.(type) {
	case Inbox:
		sql = `UPDATE items SET list = 'inbox', updated_at = now()` + where
	case Trash:
		sql = `UPDATE items SET list = 'trash', trashed_at = now(), updated_at = now()` + where
	case Note:
		sql = `UPDATE items SET list = 'notes', updated_at = now()` + where
	case Someday:
		sql = `UPDATE items SET list = 'someday', updated_at = now()` + where
	case DoneNow:
		sql = `UPDATE items SET completed_at = now(), updated_at = now()` + where
	case Next:
		sql = `UPDATE items SET list = 'next', context_id = $3, updated_at = now()` + where
		args = append(args, d.ContextID)
	case Waiting:
		sql = `UPDATE items SET list = 'waiting', waiting_for = $3, waiting_since = now(),
		       waiting_expected_at = $4, updated_at = now()` + where
		var expectedAt *time.Time
		if !d.ExpectedAt.IsZero() {
			expectedAt = &d.ExpectedAt
		}
		args = append(args, strings.TrimSpace(d.For), expectedAt)
	case Calendar:
		sql = `UPDATE items SET list = 'calendar', due_at = $3, due_all_day = $4, recurrence = $5,
               recurrence_day = CASE WHEN $5 = 'monthly' THEN extract(day FROM $3::timestamptz AT TIME ZONE
                   (SELECT timezone FROM users WHERE id = $2))::smallint END,
		       google_event_id = replace(id::text, '-', ''), google_calendar = 'belka',
		       google_push_at = now(), updated_at = now()` + where
		args = append(args, d.DueAt, d.AllDay, d.Recurrence)
	case Project:
		projectID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO projects (id, user_id, title, outcome, plan) VALUES ($1, $2, $3, $4, $5)`,
			projectID, userID, content, strings.TrimSpace(d.Outcome), strings.TrimSpace(d.Plan),
		); err != nil {
			return fmt.Errorf("insert project: %w", err)
		}
		sql = `UPDATE items SET list = 'next', content = $3, project_id = $4, context_id = $5, updated_at = now()` + where
		args = append(args, strings.TrimSpace(d.FirstStep), projectID, d.FirstContextID)
	default:
		return fmt.Errorf("unknown decision %T", d)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation: the context was deleted
			return ErrContextNotFound
		}
		return fmt.Errorf("apply %T: %w", d, err)
	}
	switch d := d.(type) {
	case Calendar:
		return addDueReminder(ctx, tx, userID, itemID)
	case Waiting:
		if !d.ExpectedAt.IsZero() {
			return addFollowup(ctx, tx, userID, itemID)
		}
	}
	return nil
}
