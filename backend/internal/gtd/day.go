package gtd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Day is a local day of the user: the date and the instants it spans.
type Day struct {
	Date     string    // YYYY-MM-DD
	From, To time.Time // [From, To): a local day may be 23 or 25 hours long
}

// LocalDay returns the day t falls on in loc.
func LocalDay(t time.Time, loc *time.Location) Day {
	l := t.In(loc)
	from := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	return Day{Date: from.Format(time.DateOnly), From: from, To: from.AddDate(0, 0, 1)}
}

// PlanItem is an item of a day plan with the time spent on it that day.
type PlanItem struct {
	ID         uuid.UUID
	Content    string
	List       List
	DueAt      time.Time // calendar; zero for a next action
	DueAllDay  bool
	MeetingURL string
	ReadOnly   bool // an event of the user's main Google calendar: it cannot be completed
	Done       bool
	Spent      time.Duration // logged on the day, the running timer included
	Running    bool
}

// Timer is the user's running timer.
type Timer struct {
	ItemID    uuid.UUID
	Content   string
	StartedAt time.Time
}

// DayPlan returns the plan of the day: its calendar items by time, then the chosen
// next actions in the order they were chosen; done ones are included. now counts the
// running timer.
func (s *Service) DayPlan(ctx context.Context, userID uuid.UUID, day Day, now time.Time) ([]PlanItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT i.id, i.content, i.list, i.due_at, i.due_all_day, coalesce(i.google_meeting_url, ''),
		       i.google_calendar IS NOT DISTINCT FROM 'primary', i.completed_at IS NOT NULL,
		       coalesce((SELECT sum(coalesce(t.seconds, greatest(0, extract(epoch FROM $5 - t.started_at))))
		                 FROM time_entries t WHERE t.item_id = i.id AND t.day = $4::date), 0)::int,
		       EXISTS (SELECT 1 FROM time_entries t WHERE t.item_id = i.id AND t.seconds IS NULL)
		FROM items i
		LEFT JOIN day_plan p ON p.item_id = i.id AND p.user_id = $1 AND p.day = $4::date
		WHERE i.user_id = $1 AND i.list <> 'trash'
		  AND (p.item_id IS NOT NULL OR (i.list = 'calendar' AND i.due_at >= $2 AND i.due_at < $3))
		ORDER BY p.item_id IS NOT NULL, i.due_at, p.added_at, i.id`,
		userID, day.From, day.To, day.Date, now)
	if err != nil {
		return nil, fmt.Errorf("day plan: %w", err)
	}
	plan, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PlanItem, error) {
		var (
			it      PlanItem
			due     *time.Time
			allDay  *bool
			seconds int
		)
		err := row.Scan(&it.ID, &it.Content, &it.List, &due, &allDay, &it.MeetingURL, &it.ReadOnly, &it.Done, &seconds, &it.Running)
		if due != nil {
			it.DueAt = *due
		}
		if allDay != nil {
			it.DueAllDay = *allDay
		}
		it.Spent = time.Duration(seconds) * time.Second
		return it, err
	})
	if err != nil {
		return nil, fmt.Errorf("day plan: %w", err)
	}
	return plan, nil
}

// TogglePlan adds an open next action of the user to the day's plan, or takes it out
// if it is there; planned reports which. ErrNotOpen if there is no such next action.
func (s *Service) TogglePlan(ctx context.Context, userID, itemID uuid.UUID, day Day) (planned bool, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM day_plan WHERE user_id = $1 AND day = $2::date AND item_id = $3`, userID, day.Date, itemID)
		if err != nil {
			return fmt.Errorf("unplan item: %w", err)
		}
		if tag.RowsAffected() > 0 {
			planned = false
			return nil
		}
		tag, err = tx.Exec(ctx, `
			INSERT INTO day_plan (user_id, day, item_id)
			SELECT $1, $2::date, id FROM items
			WHERE id = $3 AND user_id = $1 AND list = 'next' AND completed_at IS NULL`, userID, day.Date, itemID)
		if err != nil {
			return fmt.Errorf("plan item: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotOpen
		}
		planned = true
		return nil
	})
	return planned, err
}

// stopTimerSQL stops the running timers matched by the condition after it ($1 is the user).
const stopTimerSQL = `
	UPDATE time_entries SET seconds = greatest(0, extract(epoch FROM now() - started_at))::int
	WHERE user_id = $1 AND seconds IS NULL`

// StartTimer stops the user's running timer, if any, and starts one on an open item of
// theirs, counted to day. ErrNotOpen if there is no such item.
func (s *Service) StartTimer(ctx context.Context, userID, itemID uuid.UUID, day Day) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, stopTimerSQL, userID); err != nil {
			return fmt.Errorf("stop timer: %w", err)
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO time_entries (id, user_id, item_id, day, started_at)
			SELECT $1, $2, id, $4::date, now() FROM items
			WHERE id = $3 AND user_id = $2 AND completed_at IS NULL AND list NOT IN ('trash', 'inbox')`,
			id, userID, itemID, day.Date)
		if err != nil {
			return fmt.Errorf("start timer: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotOpen
		}
		return nil
	})
}

// StopTimer stops the user's running timer; stopped is false if none was running.
func (s *Service) StopTimer(ctx context.Context, userID uuid.UUID) (stopped bool, err error) {
	tag, err := s.pool.Exec(ctx, stopTimerSQL, userID)
	if err != nil {
		return false, fmt.Errorf("stop timer: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// RunningTimer returns the user's running timer; ok is false if none is running.
func (s *Service) RunningTimer(ctx context.Context, userID uuid.UUID) (t Timer, ok bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT t.item_id, i.content, t.started_at
		FROM time_entries t JOIN items i ON i.id = t.item_id
		WHERE t.user_id = $1 AND t.seconds IS NULL`, userID,
	).Scan(&t.ItemID, &t.Content, &t.StartedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Timer{}, false, nil
	}
	if err != nil {
		return Timer{}, false, fmt.Errorf("running timer: %w", err)
	}
	return t, true, nil
}

// LogTime records time spent on an item of the user on day. ErrNotFound if the item is
// not theirs.
func (s *Service) LogTime(ctx context.Context, userID, itemID uuid.UUID, day Day, spent time.Duration) error {
	if spent <= 0 {
		return fmt.Errorf("log time: %v is not a duration", spent)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO time_entries (id, user_id, item_id, day, seconds)
		SELECT $1, $2, id, $4::date, $5 FROM items WHERE id = $3 AND user_id = $2`,
		id, userID, itemID, day.Date, int(spent.Seconds()))
	if err != nil {
		return fmt.Errorf("log time: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DoneItem is an item completed on a day, with the time logged on it that day.
type DoneItem struct {
	ID      uuid.UUID
	Content string
	Spent   time.Duration
}

// DoneOn returns what the user completed on day, in that order.
func (s *Service) DoneOn(ctx context.Context, userID uuid.UUID, day Day) ([]DoneItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT i.id, i.content,
		       coalesce((SELECT sum(t.seconds) FROM time_entries t WHERE t.item_id = i.id AND t.day = $4::date), 0)::int
		FROM items i
		WHERE i.user_id = $1 AND i.completed_at >= $2 AND i.completed_at < $3
		ORDER BY i.completed_at, i.id`, userID, day.From, day.To, day.Date)
	if err != nil {
		return nil, fmt.Errorf("done items: %w", err)
	}
	done, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (DoneItem, error) {
		var (
			d       DoneItem
			seconds int
		)
		err := row.Scan(&d.ID, &d.Content, &seconds)
		d.Spent = time.Duration(seconds) * time.Second
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("done items: %w", err)
	}
	return done, nil
}

// TimeOn returns the time the user logged on day, the running timer counted up to now.
func (s *Service) TimeOn(ctx context.Context, userID uuid.UUID, day Day, now time.Time) (time.Duration, error) {
	var seconds int
	if err := s.pool.QueryRow(ctx, `
		SELECT coalesce(sum(coalesce(seconds, greatest(0, extract(epoch FROM $3 - started_at)))), 0)::int
		FROM time_entries WHERE user_id = $1 AND day = $2::date`, userID, day.Date, now,
	).Scan(&seconds); err != nil {
		return 0, fmt.Errorf("time on day: %w", err)
	}
	return time.Duration(seconds) * time.Second, nil
}
