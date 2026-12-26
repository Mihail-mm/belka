package google

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

// ClaimPull implements PullStore.
func (s *PGStore) ClaimPull(ctx context.Context) (PullJob, error) {
	j, err := s.claimPull(ctx, `(
		SELECT user_id FROM google_accounts WHERE pull_at <= now()
		ORDER BY pull_at LIMIT 1
		FOR UPDATE SKIP LOCKED)`)
	if errors.Is(err, pgx.ErrNoRows) {
		return PullJob{}, ErrNoPullJob
	}
	return j, err
}

// ClaimUserPull implements PullStore.
func (s *PGStore) ClaimUserPull(ctx context.Context, userID uuid.UUID) (PullJob, error) {
	j, err := s.claimPull(ctx, `$2`, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PullJob{}, ErrNotConnected
	}
	return j, err
}

// claimPull moves the next pull of the account of the user picked by userSQL
// pullInterval on and returns the account; pgx.ErrNoRows if there is none.
func (s *PGStore) claimPull(ctx context.Context, userSQL string, args ...any) (PullJob, error) {
	var (
		j          PullJob
		telegramID string
		locale     string
	)
	err := s.pool.QueryRow(ctx, `
		UPDATE google_accounts a SET pull_at = now() + make_interval(secs => $1)
		FROM users u, user_identities ui
		WHERE a.user_id = `+userSQL+`
		  AND u.id = a.user_id AND ui.user_id = a.user_id AND ui.provider = 'telegram'
		RETURNING a.id, a.calendar_id, a.refresh_token, a.user_id, ui.external_id, u.locale, u.timezone`,
		append([]any{pullInterval.Seconds()}, args...)...,
	).Scan(&j.AccountID, &j.CalendarID, &j.SealedToken, &j.Owner.UserID, &telegramID, &locale, &j.Owner.Timezone)
	if errors.Is(err, pgx.ErrNoRows) {
		return PullJob{}, err
	}
	if err != nil {
		return PullJob{}, fmt.Errorf("claim google pull: %w", err)
	}
	j.Owner.TelegramID, err = strconv.ParseInt(telegramID, 10, 64)
	if err != nil {
		return PullJob{}, fmt.Errorf("telegram id %q: %w", telegramID, err)
	}
	j.Owner.Locale = i18n.Locale(locale)
	return j, nil
}

// pullable limits a query to the items a pull may change ($1 user, $2 calendar,
// $3 the batch's FetchedAt): open calendar items that are not waiting for a push and
// that Google last agreed with before the listing started. A push that ended after it
// is newer than what the pull read.
const pullable = ` user_id = $1 AND google_calendar = $2 AND list = 'calendar' AND completed_at IS NULL
	AND google_push_at IS NULL AND google_synced_at < $3`

// MissingEvents implements PullStore.
func (s *PGStore) MissingEvents(ctx context.Context, b PullBatch) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT google_event_id FROM items
		WHERE`+pullable+` AND due_at >= $4 AND due_at < $5 AND google_event_id <> ALL($6)`,
		b.UserID, b.Calendar, b.FetchedAt, b.From, b.To, eventIDs(b.Events))
	if err != nil {
		return nil, fmt.Errorf("missing events: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("missing events: %w", err)
	}
	return ids, nil
}

// ApplyPull implements PullStore:
//   - an event without an item becomes an open calendar item with a reminder;
//   - an item whose event changed takes its title, time and details (call link, place,
//     description); its reminder moves only if the title or time did;
//   - an item whose event is gone goes to the trash («Belka») or is deleted (a copy of
//     the main calendar, also once it is in the past).
//
// Items the pull may not change (see pullable) are left alone.
func (s *PGStore) ApplyPull(ctx context.Context, b PullBatch) (bool, error) {
	var changed bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		changed = false
		// The lock orders the pull with DeleteAccount: after a disconnect it must not
		// bring back what DeleteAccount reset or deleted. It also orders two pulls of the
		// account (a manual one during the background one): the second sees the items
		// the first made instead of making them again.
		var connected int
		err := tx.QueryRow(ctx,
			`SELECT 1 FROM google_accounts WHERE user_id = $1 AND id = $2 FOR NO KEY UPDATE`, b.UserID, b.AccountID,
		).Scan(&connected)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock google account: %w", err)
		}
		known, err := lockKnownItems(ctx, tx, b)
		if err != nil {
			return err
		}
		for _, e := range b.Events {
			it, ok := known[e.ID]
			switch {
			case !ok:
				err = insertPulled(ctx, tx, b, e)
			case it.pullable && it.differs(e):
				err = updatePulled(ctx, tx, b.UserID, it, e)
			default:
				continue
			}
			if err != nil {
				return err
			}
			changed = true
		}
		dropped, err := dropMissing(ctx, tx, b)
		changed = changed || dropped
		return err
	})
	return changed, err
}

// knownItem is an item of a batch event as it is in Belka.
type knownItem struct {
	id          uuid.UUID
	pullable    bool
	content     string
	dueAt       time.Time
	allDay      bool
	meetingURL  string
	location    string
	description string
}

func (it knownItem) differs(e RemoteEvent) bool {
	return it.moved(e) || it.meetingURL != e.MeetingURL || it.location != e.Location || it.description != e.Description
}

// moved reports whether the event's reminder is no longer the item's: its text or time changed.
func (it knownItem) moved(e RemoteEvent) bool {
	return it.content != e.Summary || !it.dueAt.Equal(e.Start) || it.allDay != e.AllDay
}

// lockKnownItems returns the items of the batch's events by event ID, in any list.
func lockKnownItems(ctx context.Context, tx pgx.Tx, b PullBatch) (map[string]knownItem, error) {
	rows, err := tx.Query(ctx, `
		SELECT google_event_id, id, (`+pullable+`), content, due_at, due_all_day,
		       coalesce(google_meeting_url, ''), coalesce(google_location, ''), coalesce(google_description, '')
		FROM items
		WHERE user_id = $1 AND google_calendar = $2 AND google_event_id = ANY($4)
		FOR UPDATE`,
		b.UserID, b.Calendar, b.FetchedAt, eventIDs(b.Events))
	if err != nil {
		return nil, fmt.Errorf("lock pulled items: %w", err)
	}
	known := make(map[string]knownItem)
	var (
		eventID string
		it      knownItem
	)
	_, err = pgx.ForEachRow(rows, []any{
		&eventID, &it.id, &it.pullable, &it.content, &it.dueAt, &it.allDay, &it.meetingURL, &it.location, &it.description,
	}, func() error {
		known[eventID] = it
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("lock pulled items: %w", err)
	}
	return known, nil
}

func insertPulled(ctx context.Context, tx pgx.Tx, b PullBatch, e RemoteEvent) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO items (id, user_id, list, content, source, due_at, due_all_day,
		                   google_event_id, google_calendar, google_synced_at,
		                   google_meeting_url, google_location, google_description)
		VALUES ($1, $2, 'calendar', $3, 'google', $4, $5, $6, $7, now(), NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''))`,
		id, b.UserID, e.Summary, e.Start, e.AllDay, e.ID, b.Calendar, e.MeetingURL, e.Location, e.Description,
	); err != nil {
		return fmt.Errorf("insert pulled item: %w", err)
	}
	return addDueReminder(ctx, tx, id)
}

func updatePulled(ctx context.Context, tx pgx.Tx, userID uuid.UUID, it knownItem, e RemoteEvent) error {
	if _, err := tx.Exec(ctx, `
		UPDATE items SET content = $3, due_at = $4, due_all_day = $5,
		       recurrence_time = CASE WHEN items.due_at = $4 AND items.due_all_day = $5 THEN recurrence_time END,
		       recurrence_day = CASE WHEN recurrence = 'monthly'
		           AND (items.due_at AT TIME ZONE u.timezone)::date <> ($4::timestamptz AT TIME ZONE u.timezone)::date
		           THEN extract(day FROM $4::timestamptz AT TIME ZONE u.timezone)::smallint ELSE recurrence_day END,
		       google_meeting_url = NULLIF($6, ''), google_location = NULLIF($7, ''), google_description = NULLIF($8, ''),
		       google_synced_at = now(), updated_at = now()
		FROM users u
		WHERE items.id = $1 AND items.user_id = $2 AND u.id = items.user_id`,
		it.id, userID, e.Summary, e.Start, e.AllDay, e.MeetingURL, e.Location, e.Description,
	); err != nil {
		return fmt.Errorf("update pulled item: %w", err)
	}
	if !it.moved(e) {
		return nil
	}
	itemID := it.id
	if _, err := tx.Exec(ctx,
		`DELETE FROM reminders WHERE item_id = $1 AND kind = 'item_due' AND sent_at IS NULL`, itemID,
	); err != nil {
		return fmt.Errorf("cancel due reminder: %w", err)
	}
	return addDueReminder(ctx, tx, itemID)
}

// addDueReminder schedules the reminder of a pulled item as gtd schedules a clarified
// one: at its time, or at 09:00 of its day for an all-day item. A pull also reads the
// last day, so a time already passed gets no reminder.
func addDueReminder(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO reminders (id, user_id, item_id, kind, fire_at)
		SELECT $1, i.user_id, i.id, 'item_due', f.fire_at
		FROM items i
		JOIN users u ON u.id = i.user_id
		CROSS JOIN LATERAL (SELECT CASE WHEN i.due_all_day
		        THEN ((i.due_at AT TIME ZONE u.timezone)::date + time '09:00') AT TIME ZONE u.timezone
		        ELSE i.due_at END AS fire_at) f
		WHERE i.id = $2 AND f.fire_at > now()`, id, itemID,
	); err != nil {
		return fmt.Errorf("add due reminder: %w", err)
	}
	return nil
}

// dropMissing removes the items whose events the batch lacks: those of «Belka» in the
// window go to the trash with their reminders; copies of the main calendar are deleted,
// the past ones too.
func dropMissing(ctx context.Context, tx pgx.Tx, b PullBatch) (bool, error) {
	ids := eventIDs(b.Events)
	if b.Calendar == calendarPrimary {
		tag, err := tx.Exec(ctx, `
			DELETE FROM items WHERE`+pullable+` AND due_at < $4 AND google_event_id <> ALL($5)`,
			b.UserID, b.Calendar, b.FetchedAt, b.To, ids)
		if err != nil {
			return false, fmt.Errorf("delete copies of gone events: %w", err)
		}
		return tag.RowsAffected() > 0, nil
	}
	rows, err := tx.Query(ctx, `
		UPDATE items SET list = 'trash', trashed_at = now(), updated_at = now()
		WHERE`+pullable+` AND due_at >= $4 AND due_at < $5 AND google_event_id <> ALL($6)
		RETURNING id`,
		b.UserID, b.Calendar, b.FetchedAt, b.From, b.To, ids)
	if err != nil {
		return false, fmt.Errorf("trash items of gone events: %w", err)
	}
	trashed, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return false, fmt.Errorf("trash items of gone events: %w", err)
	}
	if len(trashed) == 0 {
		return false, nil
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM reminders WHERE item_id = ANY($1) AND sent_at IS NULL`, trashed,
	); err != nil {
		return false, fmt.Errorf("cancel reminders of trashed items: %w", err)
	}
	return true, nil
}

// eventIDs returns the events' IDs, never nil: "<> ALL(NULL)" matches nothing.
func eventIDs(events []RemoteEvent) []string {
	ids := make([]string, 0, len(events))
	for _, e := range events {
		ids = append(ids, e.ID)
	}
	return ids
}
