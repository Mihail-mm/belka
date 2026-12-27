package telegram

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
)

// Errors returned by parseDue.
var (
	errBadDate  = errors.New("unrecognized date")
	errPastDate = errors.New("date is in the past")
)

// "25.12", "25.12.2027", optionally followed by "14:30".
var dueRe = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})(?:\.(\d{4}))?(?:\s+(\d{1,2}):(\d{2}))?$`)

// parseDue parses a calendar date typed by the user, interpreted in loc.
// Without a time the item is all-day and DueAt is local midnight.
// Without a year the nearest future occurrence is used.
func parseDue(text string, now time.Time, loc *time.Location) (dueAt time.Time, allDay bool, err error) {
	m := dueRe.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return time.Time{}, false, errBadDate
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	allDay = m[4] == ""
	hour, minute := 0, 0
	if !allDay {
		hour, _ = strconv.Atoi(m[4])
		minute, _ = strconv.Atoi(m[5])
		if hour > 23 || minute > 59 {
			return time.Time{}, false, errBadDate
		}
	}

	now = now.In(loc)
	first, last := now.Year(), now.Year()+4 // Include the next leap year for 29.02.
	if m[3] != "" {
		first, _ = strconv.Atoi(m[3])
		last = first
	}
	for year := first; year <= last; year++ {
		wall := time.Date(year, time.Month(month), day, hour, minute, 0, 0, time.UTC)
		if wall.Day() != day || int(wall.Month()) != month {
			continue
		}
		at, exact := gtd.LocalTime(wall, loc)
		if at.Before(now) && !(allDay && at.Year() == now.Year() && at.YearDay() == now.YearDay()) {
			if m[3] != "" {
				return time.Time{}, false, errPastDate
			}
			continue
		}
		if !exact && !allDay {
			return time.Time{}, false, errBadDate
		}
		return at, allDay, nil
	}
	return time.Time{}, false, errBadDate
}
