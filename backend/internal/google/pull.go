package google

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

const (
	pullPollInterval = 30 * time.Second
	// pullInterval is how often an account is read; a failed or crashed pull waits as long.
	pullInterval = 2 * time.Minute
	// A pull reads the events overlapping this window around now.
	pullBehind = 24 * time.Hour
	pullAhead  = 30 * 24 * time.Hour
)

// Calendars a pull reads: the «Belka» calendar Belka writes to, and the user's main
// calendar, copied read-only (items.google_calendar).
const (
	calendarBelka   = "belka"
	calendarPrimary = "primary"
)

// ErrNoPullJob means no account is due for a pull.
var ErrNoPullJob = errors.New("no google pull job")

// PullJob is a connected account to read.
type PullJob struct {
	Owner       Owner
	AccountID   uuid.UUID
	CalendarID  string // the «Belka» calendar
	SealedToken []byte
}

// PullBatch is what one calendar looked like in Google.
type PullBatch struct {
	UserID    uuid.UUID
	AccountID uuid.UUID
	Calendar  string // calendarBelka or calendarPrimary
	Events    []RemoteEvent
	From, To  time.Time // the window the events were listed for
	FetchedAt time.Time // when the listing started
}

// PullStore keeps what pulls read (PGStore).
type PullStore interface {
	// ClaimPull returns the account due earliest and moves its next pull pullInterval on.
	ClaimPull(ctx context.Context) (PullJob, error)
	// ClaimUserPull does the same for the user's account, due or not; ErrNotConnected if none.
	ClaimUserPull(ctx context.Context, userID uuid.UUID) (PullJob, error)
	// MissingEvents returns the event IDs of the batch calendar's open items in the
	// window that the batch lacks: deleted in Google, or moved out of the window.
	MissingEvents(ctx context.Context, b PullBatch) ([]string, error)
	// ApplyPull makes the items match the batch; changed reports whether any did.
	ApplyPull(ctx context.Context, b PullBatch) (changed bool, err error)
	DeleteAccount(ctx context.Context, userID, accountID uuid.UUID) (deleted bool, err error)
}

// EventReader reads events from Google Calendar (Client).
type EventReader interface {
	ListEvents(ctx context.Context, refreshToken, calendarID string, from, to time.Time, loc *time.Location) ([]RemoteEvent, error)
	GetEvent(ctx context.Context, refreshToken, calendarID, eventID string, loc *time.Location) (RemoteEvent, bool, error)
}

// Waker is told when the reminders changed (scheduler.Scheduler).
type Waker interface {
	Wake()
}

// Puller brings changes made in Google into Belka: events of the «Belka» calendar
// become calendar items and follow their edits and deletions; events of the main
// calendar are copied read-only.
type Puller struct {
	store  PullStore
	events EventReader
	cipher *Cipher
	waker  Waker
	lost   connectionLoss
	logger *slog.Logger
	now    func() time.Time
}

// NewPuller returns a Puller.
func NewPuller(s PullStore, events EventReader, cipher *Cipher, w Waker, m Messenger, logger *slog.Logger) *Puller {
	return &Puller{
		store: s, events: events, cipher: cipher, waker: w, logger: logger, now: time.Now,
		lost: connectionLoss{accounts: s, messenger: m, logger: logger},
	}
}

// Run pulls the accounts as they become due until ctx is cancelled.
func (p *Puller) Run(ctx context.Context) {
	ticker := time.NewTicker(pullPollInterval)
	defer ticker.Stop()
	for {
		p.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (p *Puller) drain(ctx context.Context) {
	for ctx.Err() == nil {
		job, err := p.store.ClaimPull(ctx)
		if errors.Is(err, ErrNoPullJob) {
			return
		}
		if err != nil {
			if ctx.Err() == nil {
				p.logger.Error("claim google pull", "err", err)
			}
			return
		}
		err = p.pull(ctx, job)
		if err != nil && !errors.Is(err, ErrNotConnected) && ctx.Err() == nil {
			p.logger.Error("google pull", "user_id", job.Owner.UserID, "err", err)
		}
	}
}

// PullNow reads the user's calendars at once, as the user asked to. It returns
// ErrNotConnected if the user has no connection, or Google no longer accepts it.
func (p *Puller) PullNow(ctx context.Context, userID uuid.UUID) error {
	job, err := p.store.ClaimUserPull(ctx, userID)
	if err != nil {
		return err
	}
	return p.pull(ctx, job)
}

// pull reads the account's calendars into Belka. If Google no longer accepts the
// connection, it is forgotten, the user is told so, and the error is ErrNotConnected.
func (p *Puller) pull(ctx context.Context, j PullJob) error {
	forget := func(revokeManually bool, cause error) error {
		if err := p.lost.forget(ctx, j.Owner, j.AccountID, revokeManually, cause); err != nil {
			return err
		}
		return ErrNotConnected
	}
	refreshToken, err := p.cipher.Open(j.SealedToken)
	if err != nil {
		return forget(true, err)
	}
	loc, err := time.LoadLocation(j.Owner.Timezone)
	if err != nil {
		return fmt.Errorf("load timezone %q: %w", j.Owner.Timezone, err)
	}
	changed := false
	for _, calendar := range []string{calendarBelka, calendarPrimary} {
		c, err := p.pullCalendar(ctx, j, refreshToken, calendar, loc)
		if errors.Is(err, ErrAccessLost) {
			return forget(false, err)
		}
		if err != nil {
			return fmt.Errorf("%s calendar: %w", calendar, err)
		}
		changed = changed || c
	}
	if changed {
		p.waker.Wake() // the scheduler must see the reminders added or moved
	}
	return nil
}

func (p *Puller) pullCalendar(ctx context.Context, j PullJob, refreshToken, calendar string, loc *time.Location) (bool, error) {
	googleID := j.CalendarID
	if calendar == calendarPrimary {
		googleID = "primary"
	}
	now := p.now()
	b := PullBatch{
		UserID: j.Owner.UserID, AccountID: j.AccountID, Calendar: calendar,
		From: now.Add(-pullBehind), To: now.Add(pullAhead), FetchedAt: now,
	}
	events, err := p.events.ListEvents(ctx, refreshToken, googleID, b.From, b.To, loc)
	if err != nil {
		return false, err
	}
	b.Events = events
	if calendar == calendarBelka {
		if err := p.addMoved(ctx, &b, refreshToken, googleID, loc); err != nil {
			return false, err
		}
	}
	for i := range b.Events {
		if b.Events[i].Summary == "" {
			b.Events[i].Summary = i18n.T(j.Owner.Locale, i18n.GoogleUntitled)
		}
	}
	return p.store.ApplyPull(ctx, b)
}

// addMoved adds to b the «Belka» events missing from it that still exist: moved out of
// the window, their items must move with them, not go to the trash. A copy of the main
// calendar can just lose such an event; it comes back when it is near again.
func (p *Puller) addMoved(ctx context.Context, b *PullBatch, refreshToken, calendarID string, loc *time.Location) error {
	missing, err := p.store.MissingEvents(ctx, *b)
	if err != nil {
		return err
	}
	for _, id := range missing {
		e, found, err := p.events.GetEvent(ctx, refreshToken, calendarID, id, loc)
		if err != nil {
			return err
		}
		if found {
			b.Events = append(b.Events, e)
		}
	}
	return nil
}

// accountDeleter forgets a connection (PGStore).
type accountDeleter interface {
	DeleteAccount(ctx context.Context, userID, accountID uuid.UUID) (deleted bool, err error)
}

// connectionLoss forgets a connection Google no longer accepts (access revoked,
// calendar deleted, or the token key changed) and tells the user once to connect again.
type connectionLoss struct {
	accounts  accountDeleter
	messenger Messenger
	logger    *slog.Logger
}

func (l connectionLoss) forget(ctx context.Context, o Owner, accountID uuid.UUID, revokeManually bool, cause error) error {
	l.logger.Warn("google calendar connection lost", "user_id", o.UserID, "err", cause)
	deleted, err := l.accounts.DeleteAccount(ctx, o.UserID, accountID)
	if err != nil || !deleted {
		return err
	}
	text := i18n.T(o.Locale, i18n.GoogleLost)
	if revokeManually {
		text += "\n\n" + i18n.T(o.Locale, i18n.GoogleRevokeManually)
	}
	return l.messenger.SendText(ctx, o.TelegramID, text)
}
