package gtd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrBadFilter is returned for a filter the board cannot apply.
var ErrBadFilter = errors.New("bad filter")

// TimeBy is which moment of an item a period filters by.
type TimeBy string

const (
	// ByCreated is when the item was captured.
	ByCreated TimeBy = "created"
	// ByDue is a calendar item's date or a waiting item's expected day; items without one are left out.
	ByDue TimeBy = "due"
)

// Sources an item can be filtered by: how it was captured, or forwarded.
const (
	SourceText      = "text"
	SourceVoice     = "voice"
	SourceMedia     = "media"
	SourceGoogle    = "google"
	SourceForwarded = "forwarded"
)

// Filter narrows the items of a list; its zero value keeps them all. Within one field
// any value matches, except tags and properties, which must all be on the item.
type Filter struct {
	TimeBy      TimeBy
	From, To    time.Time // the period [From, To); a zero bound is open
	Sources     []string
	ContextIDs  []uuid.UUID
	ProjectIDs  []uuid.UUID
	Tags        []string
	Properties  []Property
	Query       string // in the item's text or its comments, case-insensitive
	HasMedia    bool
	HasComments bool
}

// FilteredPage returns the first size open items of list that pass f, and whether there are more.
func (s *Service) FilteredPage(ctx context.Context, userID uuid.UUID, list List, f Filter, size int) ([]Entry, bool, error) {
	return s.entryPage(ctx, userID, list, nil, f, 0, size)
}

// filterSQL is f as a condition on items i; its placeholders are numbered from $first.
func filterSQL(f Filter, first int) (string, []any, error) {
	w := filterWriter{next: first}
	if err := w.period(f); err != nil {
		return "", nil, err
	}
	if err := w.sources(f.Sources); err != nil {
		return "", nil, err
	}
	if len(f.ContextIDs) > 0 {
		w.add("i.context_id = ANY(" + w.arg(f.ContextIDs) + ")")
	}
	if len(f.ProjectIDs) > 0 {
		w.add("i.project_id = ANY(" + w.arg(f.ProjectIDs) + ")")
	}
	if len(f.Tags) > 0 {
		tags, err := normalizeTags(f.Tags)
		if err != nil {
			return "", nil, err
		}
		w.add("(SELECT count(*) FROM item_tags t WHERE t.item_id = i.id AND t.tag = ANY(" + w.arg(tags) + ")) = " + w.arg(len(tags)))
	}
	for _, p := range f.Properties {
		w.add("EXISTS (SELECT 1 FROM item_properties p WHERE p.item_id = i.id AND p.key = " + w.arg(p.Key) + " AND p.value = " + w.arg(p.Value) + ")")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		pattern := w.arg("%" + likeEscaper.Replace(q) + "%")
		w.add("(i.content ILIKE " + pattern + " OR i.description ILIKE " + pattern + " OR EXISTS (SELECT 1 FROM item_comments c WHERE c.item_id = i.id AND c.body ILIKE " + pattern + "))")
	}
	if f.HasMedia {
		w.add("EXISTS (SELECT 1 FROM item_media m WHERE m.item_id = i.id)")
	}
	if f.HasComments {
		w.add("EXISTS (SELECT 1 FROM item_comments c WHERE c.item_id = i.id)")
	}
	if len(w.conds) == 0 {
		return "true", nil, nil
	}
	return strings.Join(w.conds, " AND "), w.args, nil
}

// likeEscaper makes the user's text match literally in ILIKE, whose escape character is '\'.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

type filterWriter struct {
	conds []string
	args  []any
	next  int
}

func (w *filterWriter) add(cond string) { w.conds = append(w.conds, cond) }

func (w *filterWriter) arg(v any) string {
	w.args = append(w.args, v)
	w.next++
	return "$" + strconv.Itoa(w.next-1)
}

func (w *filterWriter) period(f Filter) error {
	var at string
	switch f.TimeBy {
	case "":
		if !f.From.IsZero() || !f.To.IsZero() {
			return fmt.Errorf("%w: a period needs what to filter by", ErrBadFilter)
		}
		return nil
	case ByCreated:
		at = "i.created_at"
	case ByDue:
		at = "coalesce(i.due_at, i.waiting_expected_at)"
		w.add(at + " IS NOT NULL")
	default:
		return fmt.Errorf("%w: time by %q", ErrBadFilter, f.TimeBy)
	}
	if !f.From.IsZero() {
		w.add(at + " >= " + w.arg(f.From))
	}
	if !f.To.IsZero() {
		w.add(at + " < " + w.arg(f.To))
	}
	return nil
}

func (w *filterWriter) sources(sources []string) error {
	if len(sources) == 0 {
		return nil
	}
	var captured []string
	forwarded := false
	for _, s := range sources {
		switch s {
		case SourceText, SourceVoice, SourceMedia, SourceGoogle:
			captured = append(captured, s)
		case SourceForwarded:
			forwarded = true
		default:
			return fmt.Errorf("%w: source %q", ErrBadFilter, s)
		}
	}
	var anyOf []string
	if len(captured) > 0 {
		anyOf = append(anyOf, "i.source = ANY("+w.arg(captured)+")")
	}
	if forwarded {
		anyOf = append(anyOf, "i.forward_from IS NOT NULL")
	}
	w.add("(" + strings.Join(anyOf, " OR ") + ")")
	return nil
}
