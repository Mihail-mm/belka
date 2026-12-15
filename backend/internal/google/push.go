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
	pushPollInterval = 5 * time.Second
	// pushLease is how long a claimed push may take before it is claimed again.
	pushLease = 2 * time.Minute
	// The n-th failure in a row is retried after n minutes, at most an hour.
	pushRetryStep = time.Minute
	pushRetryMax  = time.Hour
)

// ErrNoPushJob means no calendar item is due for a push.
var ErrNoPushJob = errors.New("no google push job")

// PushJob is a calendar item to push, with its owner's connection.
type PushJob struct {
	ItemID      uuid.UUID
	UserID      uuid.UUID
	TelegramID  int64
	Locale      i18n.Locale
	Timezone    string
	Content     string
	DueAt       time.Time
	AllDay      bool
	Completed   bool
	Attempts    int       // failed pushes in a row
	Version     time.Time // the item's updated_at when claimed
	AccountID   uuid.UUID
	CalendarID  string
	SealedToken []byte
}

// PushQueue holds the calendar items waiting for a push (PGStore).
type PushQueue interface {
	ClaimPush(ctx context.Context) (PushJob, error)
	// FinishPush and RetryPush do nothing if the job's connection is gone meanwhile.
	FinishPush(ctx context.Context, j PushJob) error
	RetryPush(ctx context.Context, j PushJob, retryAt time.Time) error
	DeleteAccount(ctx context.Context, userID, accountID uuid.UUID) (deleted bool, err error)
}

// EventWriter writes events to Google Calendar (Client).
type EventWriter interface {
	PutEvent(ctx context.Context, refreshToken, calendarID string, e Event) error
	UpdateEvent(ctx context.Context, refreshToken, calendarID string, e Event) (found bool, err error)
}

// Pusher copies Belka's calendar items to the users' «Belka» Google calendars in
// the background, so clarifying never waits for Google.
type Pusher struct {
	queue     PushQueue
	events    EventWriter
	cipher    *Cipher
	messenger Messenger
	logger    *slog.Logger
	now       func() time.Time
}

// NewPusher returns a Pusher.
func NewPusher(q PushQueue, events EventWriter, cipher *Cipher, m Messenger, logger *slog.Logger) *Pusher {
	return &Pusher{queue: q, events: events, cipher: cipher, messenger: m, logger: logger, now: time.Now}
}

// Run pushes items as they become due until ctx is cancelled.
func (p *Pusher) Run(ctx context.Context) {
	ticker := time.NewTicker(pushPollInterval)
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

func (p *Pusher) drain(ctx context.Context) {
	for ctx.Err() == nil {
		job, err := p.queue.ClaimPush(ctx)
		if errors.Is(err, ErrNoPushJob) {
			return
		}
		if err != nil {
			if ctx.Err() == nil {
				p.logger.Error("claim google push", "err", err)
			}
			return
		}
		if err := p.push(ctx, job); err != nil && ctx.Err() == nil {
			p.logger.Error("google push", "item_id", job.ItemID, "err", err)
		}
	}
}

func (p *Pusher) push(ctx context.Context, j PushJob) error {
	refreshToken, err := p.cipher.Open(j.SealedToken)
	if err != nil {
		return p.loseAccount(ctx, j, true, err)
	}
	loc, err := time.LoadLocation(j.Timezone)
	if err != nil {
		return fmt.Errorf("load timezone %q: %w", j.Timezone, err)
	}
	err = p.write(ctx, refreshToken, j, loc)
	if ctx.Err() != nil {
		return ctx.Err() // shutting down: the lease runs out and the item is claimed again
	}
	if errors.Is(err, ErrAccessLost) {
		return p.loseAccount(ctx, j, false, err)
	}
	if err != nil {
		return p.retry(ctx, j, err)
	}
	return p.queue.FinishPush(ctx, j)
}

// write puts an open item's event. A completed item's event is only updated: if
// Google has none (the item was done before it got there), there is nothing to mark.
// The event is looked up by its fixed ID, so a push whose reply was lost still counts.
func (p *Pusher) write(ctx context.Context, refreshToken string, j PushJob, loc *time.Location) error {
	e := event(j, loc)
	if !j.Completed {
		return p.events.PutEvent(ctx, refreshToken, j.CalendarID, e)
	}
	_, err := p.events.UpdateEvent(ctx, refreshToken, j.CalendarID, e)
	return err
}

func event(j PushJob, loc *time.Location) Event {
	summary := j.Content
	if j.Completed {
		summary = "✓ " + summary
	}
	return Event{ID: EventID(j.ItemID), Summary: summary, Start: j.DueAt, AllDay: j.AllDay, Location: loc}
}

func (p *Pusher) retry(ctx context.Context, j PushJob, cause error) error {
	attempt := j.Attempts + 1
	delay := min(time.Duration(attempt)*pushRetryStep, pushRetryMax)
	p.logger.Error("push to google calendar", "item_id", j.ItemID, "attempt", attempt, "err", cause)
	return p.queue.RetryPush(ctx, j, p.now().Add(delay))
}

// loseAccount forgets a connection Google no longer accepts (access revoked, calendar
// deleted, or the token key changed) and tells the user once to connect again.
func (p *Pusher) loseAccount(ctx context.Context, j PushJob, revokeManually bool, cause error) error {
	p.logger.Warn("google calendar connection lost", "user_id", j.UserID, "err", cause)
	deleted, err := p.queue.DeleteAccount(ctx, j.UserID, j.AccountID)
	if err != nil || !deleted {
		return err
	}
	text := i18n.T(j.Locale, i18n.GoogleLost)
	if revokeManually {
		text += "\n\n" + i18n.T(j.Locale, i18n.GoogleRevokeManually)
	}
	return p.messenger.SendText(ctx, j.TelegramID, text)
}
