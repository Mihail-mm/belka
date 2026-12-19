package gtd

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ValidRecurrence includes the empty rule for a one-off event.
func ValidRecurrence(rule string) bool {
	return rule == "" || rule == "daily" || rule == "weekly" || rule == "monthly"
}

// Advance in local calendar days so a DST change doesn't shift the scheduled hour.
func nextOccurrence(due, now time.Time, rule string, anchor int) time.Time {
	after := now
	if due.After(now) {
		after = due
	}
	y, m, d := after.Date()
	h, minute, sec := due.Clock()
	for {
		switch rule {
		case "monthly":
			// Keep the original day across short months (Jan 31 → Feb 28 → Mar 31).
			d = min(anchor, time.Date(y, m+1, 0, 12, 0, 0, 0, due.Location()).Day())
		case "weekly":
			d += (int(due.Weekday()) - int(after.Weekday()) + 7) % 7
		}
		next := time.Date(y, m, d, h, minute, sec, due.Nanosecond(), due.Location())
		if next.After(after) {
			return next
		}
		switch rule {
		case "monthly":
			m++
		case "weekly":
			return next.AddDate(0, 0, 7)
		default:
			d++
		}
	}
}

func repeatItem(ctx context.Context, tx pgx.Tx, userID, itemID uuid.UUID, rule string) error {
	var due, completed time.Time
	var timezone string
	var anchor int
	err := tx.QueryRow(ctx, `
        SELECT i.due_at, i.completed_at, u.timezone, coalesce(i.recurrence_day, 0)
        FROM items i JOIN users u ON u.id = i.user_id
        WHERE i.id = $1 AND i.user_id = $2`, itemID, userID).Scan(&due, &completed, &timezone, &anchor)
	if err != nil {
		return fmt.Errorf("load recurrence: %w", err)
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return err
	}
	next := nextOccurrence(due.In(loc), completed.In(loc), rule, anchor)
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
        INSERT INTO items (id,user_id,list,source,content,description,due_at,due_all_day,
                           recurrence,recurrence_day,google_event_id,google_calendar,google_push_at)
        SELECT $1::uuid,user_id,'calendar','text',content,description,$2,due_all_day,
               recurrence,recurrence_day,replace($1::uuid::text, '-', ''),'belka',now()
        FROM items WHERE id = $3 AND user_id = $4`, id, next, itemID, userID)
	if err != nil {
		return fmt.Errorf("create next occurrence: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_tags (item_id,tag) SELECT $1,tag FROM item_tags WHERE item_id = $2`, id, itemID); err != nil {
		return fmt.Errorf("copy tags: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_properties (item_id,key,value) SELECT $1,key,value FROM item_properties WHERE item_id = $2`, id, itemID); err != nil {
		return fmt.Errorf("copy properties: %w", err)
	}
	return addDueReminder(ctx, tx, userID, id)
}
