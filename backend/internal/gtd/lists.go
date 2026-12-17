package gtd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrNotOpen is returned when completing an item that is not an open item
// of a list that can be completed (already done, deleted, or in another list).
var ErrNotOpen = errors.New("item is not open")

// Entry is an open item as shown in a list.
type Entry struct {
	ID           uuid.UUID
	Content      string
	ContextName  string    // next
	ProjectTitle string    // next: a project's step
	DueAt        time.Time // calendar
	DueAllDay    bool      // calendar
	ReadOnly     bool      // calendar: an event of the user's main Google calendar
	MeetingURL   string    // calendar: the video call of the Google event it was pulled from
	Location     string    // calendar: the place of that event
	Cover        *Media    // the item's first photo or video; nil without media
	Comments     int       // how many comments the item has
	Tags         []string
	WaitingFor   string    // waiting
	WaitingSince time.Time // waiting
	// WaitingExpectedAt is the local midnight of the day the answer is expected; zero if none.
	WaitingExpectedAt time.Time
}

// listOrder is how each browsable list is sorted.
var listOrder = map[List]string{
	ListInbox:    `i.created_at, i.id`,
	ListNext:     `c.position, c.name, i.created_at, i.id`,
	ListCalendar: `i.due_at, i.id`,
	ListWaiting:  `i.created_at, i.id`,
	ListSomeday:  `i.created_at, i.id`,
	ListNotes:    `i.created_at, i.id`,
}

// ListPage returns page (from 0) of the open items in list, size per page,
// and whether more pages follow. Next actions are grouped by context, the calendar is by date.
func (s *Service) ListPage(ctx context.Context, userID uuid.UUID, list List, page, size int) ([]Entry, bool, error) {
	return s.entryPage(ctx, userID, list, nil, Filter{}, page, size)
}

// CalendarUntil is ListPage of the calendar items due at or before until, overdue ones included.
func (s *Service) CalendarUntil(ctx context.Context, userID uuid.UUID, until time.Time, page, size int) ([]Entry, bool, error) {
	return s.entryPage(ctx, userID, ListCalendar, &until, Filter{}, page, size)
}

// entryPage is ListPage limited to items due at or before dueBy, if it is not nil, that pass f.
func (s *Service) entryPage(ctx context.Context, userID uuid.UUID, list List, dueBy *time.Time, f Filter, page, size int) ([]Entry, bool, error) {
	order, ok := listOrder[list]
	if !ok {
		return nil, false, fmt.Errorf("list %q cannot be browsed", list)
	}
	if page < 0 || size <= 0 {
		return nil, false, fmt.Errorf("bad page %d of size %d", page, size)
	}
	cond, filterArgs, err := filterSQL(f, 6)
	if err != nil {
		return nil, false, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT i.id, i.content, coalesce(c.name, ''), coalesce(p.title, ''),
		       i.due_at, i.due_all_day, i.google_calendar IS NOT DISTINCT FROM 'primary', coalesce(i.google_meeting_url, ''),
		       coalesce(i.google_location, ''), m.kind, m.file_id, coalesce(m.thumb_file_id, ''),
		       (SELECT count(*) FROM item_comments WHERE item_id = i.id),
		       coalesce((SELECT array_agg(tag ORDER BY tag) FROM item_tags WHERE item_id = i.id), '{}'),
		       coalesce(i.waiting_for, ''), i.waiting_since, i.waiting_expected_at
		FROM items i
		LEFT JOIN contexts c ON c.id = i.context_id
		LEFT JOIN projects p ON p.id = i.project_id
		LEFT JOIN LATERAL (
		    SELECT kind, file_id, thumb_file_id FROM item_media
		    WHERE item_id = i.id ORDER BY message_id LIMIT 1) m ON true
		WHERE i.user_id = $1 AND i.list = $2 AND i.completed_at IS NULL
		  AND ($5::timestamptz IS NULL OR i.due_at <= $5)
		  AND `+cond+`
		ORDER BY `+order+`
		LIMIT $3 OFFSET $4`,
		append([]any{userID, list, size + 1, page * size, dueBy}, filterArgs...)..., // one extra row tells whether a next page exists
	)
	if err != nil {
		return nil, false, fmt.Errorf("list %s: %w", list, err)
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Entry, error) {
		var (
			e                      Entry
			due, waiting, expected *time.Time
			coverKind, coverFile   *string
			coverThumb             string
		)
		err := row.Scan(&e.ID, &e.Content, &e.ContextName, &e.ProjectTitle, &due, &e.DueAllDay, &e.ReadOnly, &e.MeetingURL,
			&e.Location, &coverKind, &coverFile, &coverThumb, &e.Comments, &e.Tags, &e.WaitingFor, &waiting, &expected)
		if coverKind != nil {
			e.Cover = &Media{Kind: *coverKind, FileID: *coverFile, ThumbFileID: coverThumb}
		}
		if due != nil {
			e.DueAt = *due
		}
		if waiting != nil {
			e.WaitingSince = *waiting
		}
		if expected != nil {
			e.WaitingExpectedAt = *expected
		}
		return e, err
	})
	if err != nil {
		return nil, false, fmt.Errorf("list %s: %w", list, err)
	}
	if len(entries) > size {
		return entries[:size], true, nil
	}
	return entries, false, nil
}

// Complete marks an open next action, waiting-for or calendar item as done
// and cancels its pending reminders; a calendar item is marked for a push to Google.
// Returns ErrNotOpen if there is no such open item. An event of the user's main
// Google calendar is read-only and cannot be completed.
func (s *Service) Complete(ctx context.Context, userID, itemID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE items SET completed_at = now(), updated_at = now(),
			       google_push_at = CASE WHEN list = 'calendar' THEN now() ELSE google_push_at END
			WHERE id = $1 AND user_id = $2 AND completed_at IS NULL
			  AND list IN ('next', 'waiting', 'calendar')
			  AND google_calendar IS DISTINCT FROM 'primary'`, itemID, userID)
		if err != nil {
			return fmt.Errorf("complete item: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotOpen
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM reminders WHERE item_id = $1 AND user_id = $2 AND sent_at IS NULL`, itemID, userID,
		); err != nil {
			return fmt.Errorf("cancel reminders: %w", err)
		}
		return nil
	})
}

// ProjectSummary is an active project with the number of its open next actions.
type ProjectSummary struct {
	ID          uuid.UUID
	Title       string
	NextActions int
}

// ActiveProjects returns page (from 0) of the active projects, oldest first,
// and whether more pages follow.
func (s *Service) ActiveProjects(ctx context.Context, userID uuid.UUID, page, size int) ([]ProjectSummary, bool, error) {
	if page < 0 || size <= 0 {
		return nil, false, fmt.Errorf("bad page %d of size %d", page, size)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.title, count(i.id)
		FROM projects p
		LEFT JOIN items i ON i.project_id = p.id AND i.list = 'next' AND i.completed_at IS NULL
		WHERE p.user_id = $1 AND p.status = 'active'
		GROUP BY p.id
		ORDER BY p.created_at, p.id
		LIMIT $2 OFFSET $3`,
		userID, size+1, page*size,
	)
	if err != nil {
		return nil, false, fmt.Errorf("active projects: %w", err)
	}
	projects, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ProjectSummary, error) {
		var p ProjectSummary
		err := row.Scan(&p.ID, &p.Title, &p.NextActions)
		return p, err
	})
	if err != nil {
		return nil, false, fmt.Errorf("active projects: %w", err)
	}
	if len(projects) > size {
		return projects[:size], true, nil
	}
	return projects, false, nil
}

// CompletedBetween returns what the user completed in [from, to), in that order.
func (s *Service) CompletedBetween(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT content FROM items
		WHERE user_id = $1 AND completed_at >= $2 AND completed_at < $3
		ORDER BY completed_at, id`, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("completed items: %w", err)
	}
	done, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("completed items: %w", err)
	}
	return done, nil
}
