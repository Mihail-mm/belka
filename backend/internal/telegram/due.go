package telegram

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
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
	build := func(year int) (time.Time, error) {
		t := time.Date(year, time.Month(month), day, hour, minute, 0, 0, loc)
		// time.Date normalizes 31.02 to 03.03 — reject such dates.
		if t.Day() != day || int(t.Month()) != month {
			return time.Time{}, errBadDate
		}
		return t, nil
	}
	isPast := func(t time.Time) bool {
		if allDay {
			today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
			return t.Before(today)
		}
		return t.Before(now)
	}

	if m[3] != "" {
		year, _ := strconv.Atoi(m[3])
		t, err := build(year)
		if err != nil {
			return time.Time{}, false, err
		}
		if isPast(t) {
			return time.Time{}, false, errPastDate
		}
		return t, allDay, nil
	}

	// No year: the nearest future occurrence. Four years cover 29.02.
	for year := now.Year(); year <= now.Year()+4; year++ {
		if t, err := build(year); err == nil && !isPast(t) {
			return t, allDay, nil
		}
	}
	return time.Time{}, false, errBadDate
}
