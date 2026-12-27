package gtd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrBadRecurrence is returned for a rule other than "", daily, weekly and monthly.
var ErrBadRecurrence = errors.New("recurrence is daily, weekly, monthly or empty")

// ValidRecurrence includes the empty rule for a one-off event.
func ValidRecurrence(rule string) bool {
	return rule == "" || rule == "daily" || rule == "weekly" || rule == "monthly"
}

// SetRecurrence changes how an open calendar item repeats after completion; the empty
// rule stops it repeating. A monthly item repeats on the day of the month it is due.
// Returns ErrNotOpen for an item that is not an open calendar item and ErrReadOnly for
// an event of the user's main Google calendar.
func (s *Service) SetRecurrence(ctx context.Context, userID, itemID uuid.UUID, rule string) error {
	if !ValidRecurrence(rule) {
		return ErrBadRecurrence
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var readOnly bool
		err := tx.QueryRow(ctx, `
			SELECT google_calendar IS NOT DISTINCT FROM 'primary' FROM items
			WHERE id = $1 AND user_id = $2 AND list = 'calendar' AND completed_at IS NULL
			FOR UPDATE`, itemID, userID,
		).Scan(&readOnly)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotOpen
		}
		if err != nil {
			return fmt.Errorf("lock item: %w", err)
		}
		if readOnly {
			return ErrReadOnly
		}
		if _, err := tx.Exec(ctx, `
			UPDATE items SET recurrence = $3,
			       recurrence_time = CASE WHEN recurrence = $3 THEN recurrence_time END,
				   recurrence_day = CASE WHEN recurrence = $3 THEN recurrence_day
				       WHEN $3 = 'monthly' THEN extract(day FROM due_at AT TIME ZONE
			           (SELECT timezone FROM users WHERE id = $2))::smallint END,
			       updated_at = now()
			WHERE id = $1 AND user_id = $2`, itemID, userID, rule,
		); err != nil {
			return fmt.Errorf("set recurrence: %w", err)
		}
		return nil
	})
}

// LocalTime interprets the calendar fields of a UTC wall clock in loc.
// For a missing time it returns the time shifted forward by the gap and false.
func LocalTime(wall time.Time, loc *time.Location) (time.Time, bool) {
	y, m, d := wall.Date()
	h, min, sec := wall.Clock()
	at := time.Date(y, m, d, h, min, sec, wall.Nanosecond(), loc)
	// Go can normalize a missing time backwards, even into the previous day.
	_, offset := at.Zone()
	delta := wall.Sub(at.Add(time.Duration(offset) * time.Second))
	if delta > 0 {
		at = at.Add(delta)
	}
	return at, delta == 0
}

// Advance in local calendar days so a DST change doesn't shift the scheduled hour.
func nextOccurrence(due, now, clock time.Time, rule string, anchor int) time.Time {
	after := now
	if due.After(now) {
		after = due
	}
	y, m, d := after.Date()
	h, minute, sec := clock.Clock()
	if rule == "weekly" {
		d += (int(due.Weekday()) - int(after.Weekday()) + 7) % 7
	}
	for {
		if rule == "monthly" {
			// Keep the original day across short months (Jan 31 → Feb 28 → Mar 31).
			d = min(anchor, time.Date(y, m+1, 0, 12, 0, 0, 0, due.Location()).Day())
		}
		wall := time.Date(y, m, d, h, minute, sec, clock.Nanosecond(), time.UTC)
		next, _ := LocalTime(wall, due.Location())
		// During a fall-back the same wall time can occur twice on the due date.
		if next.After(after) && (next.Year() != due.Year() || next.YearDay() != due.YearDay()) {
			return next
		}
		switch rule {
		case "monthly":
			m++
		case "weekly":
			d += 7
		default:
			d++
		}
	}
}

func repeatItem(ctx context.Context, tx pgx.Tx, userID, itemID uuid.UUID, rule string) error {
	var due, completed, clock time.Time
	var timezone string
	var anchor int
	err := tx.QueryRow(ctx, `
        SELECT i.due_at, i.completed_at, u.timezone, coalesce(i.recurrence_day, 0),
               (i.due_at AT TIME ZONE u.timezone)::date +
                   coalesce(i.recurrence_time, (i.due_at AT TIME ZONE u.timezone)::time)
        FROM items i JOIN users u ON u.id = i.user_id
        WHERE i.id = $1 AND i.user_id = $2`, itemID, userID).Scan(&due, &completed, &timezone, &anchor, &clock)
	if err != nil {
		return fmt.Errorf("load recurrence: %w", err)
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return err
	}
	next := nextOccurrence(due.In(loc), completed.In(loc), clock, rule, anchor)
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
        INSERT INTO items (id,user_id,list,source,content,description,forward_from,forward_url,due_at,due_all_day,
                           recurrence,recurrence_day,recurrence_time,google_event_id,google_calendar,google_push_at)
        SELECT $1::uuid,user_id,'calendar',CASE WHEN source = 'media' THEN 'media' ELSE 'text' END,
               content,description,forward_from,forward_url,$2,due_all_day,
               recurrence,recurrence_day,
               CASE WHEN ($2::timestamptz AT TIME ZONE $5)::time <> $6::timestamp::time THEN $6::timestamp::time END,
               replace($1::uuid::text, '-', ''),'belka',now()
        FROM items WHERE id = $3 AND user_id = $4`, id, next, itemID, userID, timezone, clock)
	if err != nil {
		return fmt.Errorf("create next occurrence: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_tags (item_id,tag) SELECT $1,tag FROM item_tags WHERE item_id = $2`, id, itemID); err != nil {
		return fmt.Errorf("copy tags: %w", err)
	}
	if _, err := tx.Exec(ctx, `
        INSERT INTO item_media (item_id,user_id,message_id,kind,file_id,thumb_file_id)
        SELECT $1,user_id,message_id,kind,file_id,thumb_file_id FROM item_media WHERE item_id = $2`, id, itemID); err != nil {
		return fmt.Errorf("copy media: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_properties (item_id,key,value) SELECT $1,key,value FROM item_properties WHERE item_id = $2`, id, itemID); err != nil {
		return fmt.Errorf("copy properties: %w", err)
	}
	return addDueReminder(ctx, tx, userID, id)
}
