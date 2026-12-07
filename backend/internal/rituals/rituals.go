// Package rituals schedules the user's recurring nudges: the daily inbox processing
// and the weekly review. Each enabled ritual has exactly one pending reminder; when it
// is sent, the next occurrence replaces it (docs/design/data-model.md §4).
package rituals

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Reminder kinds of the rituals.
const (
	KindDaily  = "daily_review"
	KindWeekly = "weekly_review"
)

// Clock is a local time of day, minute precision.
type Clock struct{ Hour, Minute int }

// ErrBadClock is returned by ParseClock for anything but H:MM or HH:MM.
var ErrBadClock = errors.New("time of day must be HH:MM")

var clockRe = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)

// ParseClock parses "21:30" or "9:05".
func ParseClock(s string) (Clock, error) {
	m := clockRe.FindStringSubmatch(s)
	if m == nil {
		return Clock{}, ErrBadClock
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	if h > 23 || mi > 59 {
		return Clock{}, ErrBadClock
	}
	return Clock{Hour: h, Minute: mi}, nil
}

func (c Clock) String() string { return fmt.Sprintf("%02d:%02d", c.Hour, c.Minute) }

// Schedule is when the user's rituals happen, in their timezone.
type Schedule struct {
	DailyOn   bool
	DailyAt   Clock
	WeeklyOn  bool
	WeeklyDay time.Weekday
	WeeklyAt  Clock
}

// NextDaily returns the first moment after now when the local clock in loc shows at.
func NextDaily(now time.Time, loc *time.Location, at Clock) time.Time {
	return next(now, loc, 0, 1, at)
}

// NextWeekly returns the first moment after now that is day at the local time at in loc.
func NextWeekly(now time.Time, loc *time.Location, day time.Weekday, at Clock) time.Time {
	l := now.In(loc)
	return next(now, loc, (int(day)-int(l.Weekday())+7)%7, 7, at)
}

// next returns at on the local day now+days, or period days later if that is not after now.
func next(now time.Time, loc *time.Location, days, period int, at Clock) time.Time {
	l := now.In(loc)
	t := time.Date(l.Year(), l.Month(), l.Day()+days, at.Hour, at.Minute, 0, 0, loc)
	if !t.After(now) {
		t = time.Date(l.Year(), l.Month(), l.Day()+days+period, at.Hour, at.Minute, 0, 0, loc)
	}
	return t
}

// Load returns the user's schedule and locks it until the end of tx.
func Load(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (Schedule, error) {
	var (
		s             Schedule
		daily, weekly string
		weeklyDay     int16
	)
	err := tx.QueryRow(ctx, `
		SELECT daily_review_enabled, to_char(daily_review_time, 'HH24:MI'),
		       weekly_review_enabled, weekly_review_dow, to_char(weekly_review_time, 'HH24:MI')
		FROM user_settings WHERE user_id = $1 FOR UPDATE`, userID,
	).Scan(&s.DailyOn, &daily, &s.WeeklyOn, &weeklyDay, &weekly)
	if err != nil {
		return Schedule{}, fmt.Errorf("load rituals: %w", err)
	}
	s.WeeklyDay = time.Weekday(weeklyDay)
	if s.DailyAt, err = ParseClock(daily); err != nil {
		return Schedule{}, fmt.Errorf("daily review time %q: %w", daily, err)
	}
	if s.WeeklyAt, err = ParseClock(weekly); err != nil {
		return Schedule{}, fmt.Errorf("weekly review time %q: %w", weekly, err)
	}
	return s, nil
}

// Save stores the user's schedule. Call Reschedule afterwards in the same tx.
func Save(ctx context.Context, tx pgx.Tx, userID uuid.UUID, s Schedule) error {
	if _, err := tx.Exec(ctx, `
		UPDATE user_settings
		SET daily_review_enabled = $2, daily_review_time = $3::time,
		    weekly_review_enabled = $4, weekly_review_dow = $5, weekly_review_time = $6::time,
		    updated_at = now()
		WHERE user_id = $1`,
		userID, s.DailyOn, s.DailyAt.String(), s.WeeklyOn, int16(s.WeeklyDay), s.WeeklyAt.String(),
	); err != nil {
		return fmt.Errorf("save rituals: %w", err)
	}
	return nil
}

// Reschedule replaces the user's pending ritual reminders with the next occurrences
// after now, by their current schedule and timezone. The caller wakes the scheduler
// after tx commits.
func Reschedule(ctx context.Context, tx pgx.Tx, userID uuid.UUID, now time.Time) error {
	for _, kind := range []string{KindDaily, KindWeekly} {
		if err := RescheduleKind(ctx, tx, userID, kind, now); err != nil {
			return err
		}
	}
	return nil
}

// RescheduleKind is Reschedule for one ritual: after one is sent, the other may be
// due at the same moment and must stay pending.
func RescheduleKind(ctx context.Context, tx pgx.Tx, userID uuid.UUID, kind string, now time.Time) error {
	s, err := Load(ctx, tx, userID)
	if err != nil {
		return err
	}
	var tz string
	if err := tx.QueryRow(ctx, `SELECT timezone FROM users WHERE id = $1`, userID).Scan(&tz); err != nil {
		return fmt.Errorf("load timezone: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return fmt.Errorf("load timezone %q: %w", tz, err)
	}
	var (
		on bool
		at time.Time
	)
	switch kind {
	case KindDaily:
		on, at = s.DailyOn, NextDaily(now, loc, s.DailyAt)
	case KindWeekly:
		on, at = s.WeeklyOn, NextWeekly(now, loc, s.WeeklyDay, s.WeeklyAt)
	default:
		return fmt.Errorf("not a ritual: %q", kind)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM reminders WHERE user_id = $1 AND kind = $2 AND sent_at IS NULL`, userID, kind,
	); err != nil {
		return fmt.Errorf("delete pending %s reminder: %w", kind, err)
	}
	if !on {
		return nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO reminders (id, user_id, kind, fire_at) VALUES ($1, $2, $3, $4)`,
		id, userID, kind, at,
	); err != nil {
		return fmt.Errorf("insert %s reminder: %w", kind, err)
	}
	return nil
}
