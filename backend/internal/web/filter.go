package web

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
)

// parseFilter reads the board's filter from the query:
//
//	time_by=created|due  from=2026-12-01  to=2026-12-31   days in the user's timezone, to inclusive
//	source=text,voice,media,google,forwarded  context=<id>,…  project=<id>,…  tag=work,trip
//	prop=area:Work (repeated)  q=text  has=media,comments
//
// Lists are comma-separated; any value of a list matches, but every tag and property must.
func parseFilter(q url.Values, loc *time.Location) (gtd.Filter, error) {
	f := gtd.Filter{TimeBy: gtd.TimeBy(q.Get("time_by")), Sources: list(q, "source"), Tags: list(q, "tag"), Query: q.Get("q")}
	var err error
	if f.From, err = day(q.Get("from"), loc); err != nil {
		return gtd.Filter{}, err
	}
	if f.To, err = day(q.Get("to"), loc); err != nil {
		return gtd.Filter{}, err
	}
	if !f.To.IsZero() {
		f.To = f.To.AddDate(0, 0, 1)
	}
	if f.ContextIDs, err = ids(q, "context"); err != nil {
		return gtd.Filter{}, err
	}
	if f.ProjectIDs, err = ids(q, "project"); err != nil {
		return gtd.Filter{}, err
	}
	for _, p := range q["prop"] {
		key, value, ok := strings.Cut(p, ":")
		if !ok || key == "" {
			return gtd.Filter{}, fmt.Errorf("%w: prop must be key:value, got %q", gtd.ErrBadFilter, p)
		}
		f.Properties = append(f.Properties, gtd.Property{Key: key, Value: value})
	}
	for _, h := range list(q, "has") {
		switch h {
		case "media":
			f.HasMedia = true
		case "comments":
			f.HasComments = true
		default:
			return gtd.Filter{}, fmt.Errorf("%w: has %q", gtd.ErrBadFilter, h)
		}
	}
	return f, nil
}

// list is a comma-separated query parameter; nil if it is absent.
func list(q url.Values, name string) []string {
	v := q.Get(name)
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

func ids(q url.Values, name string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, s := range list(q, name) {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("%w: %s %q", gtd.ErrBadFilter, name, s)
		}
		out = append(out, id)
	}
	return out, nil
}

// day is the local midnight of a "2026-12-20" day; zero if s is empty.
func day(s string, loc *time.Location) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	d, err := time.ParseInLocation(time.DateOnly, s, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: a day must look like 2026-12-20, got %q", gtd.ErrBadFilter, s)
	}
	return d, nil
}
