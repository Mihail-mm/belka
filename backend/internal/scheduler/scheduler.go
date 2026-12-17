// Package scheduler delivers reminders at their time (docs/design/uml.md §5.3).
//
// It sleeps until the nearest reminder and touches the database only when a reminder
// is due or a new one is added (Wake), so a serverless database can scale to zero.
// Delivery is at-least-once: a reminder is marked sent only after it was sent.
// Only one scheduler may run (a single replica, see docs/PLAN.md).
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

// Reminder is a due reminder with what is needed to deliver it.
type Reminder struct {
	ID         uuid.UUID
	Kind       string // KindItemDue, KindWaitingFollowup, rituals.KindDaily or rituals.KindWeekly
	TelegramID int64
	Locale     i18n.Locale
	Timezone   string
	// Of an item reminder: the item; of "item_due", its calendar date.
	ItemID      uuid.UUID
	ItemContent string
	DueAt       time.Time
	DueAllDay   bool
	ReadOnly    bool // an event of the user's main Google calendar: it cannot be completed
	Media       []gtd.Media
	// Of an item pulled from Google: its event's video call and place; empty if none.
	MeetingURL string
	Location   string
	// Of a waiting follow-up: whom the item waits for and the day the answer is expected.
	WaitingFor        string
	WaitingExpectedAt time.Time
	// Of a daily review: the number of items in the Inbox.
	InboxCount int
}

// Kinds of item reminders.
const (
	KindItemDue         = "item_due"         // a calendar item is due
	KindWaitingFollowup = "waiting_followup" // the answer to a waiting item is expected today
)

// ErrRecipientGone is returned by a Notifier when the user blocked the bot.
var ErrRecipientGone = errors.New("recipient blocked the bot")

// Notifier sends a reminder to its user.
type Notifier interface {
	Notify(ctx context.Context, r Reminder) error
}

// Store keeps reminders.
type Store interface {
	// NextFireAt returns the time of the nearest unsent reminder; ok is false if there is none.
	NextFireAt(ctx context.Context) (at time.Time, ok bool, err error)
	// Due returns up to limit unsent reminders due at now, oldest first.
	Due(ctx context.Context, now time.Time, limit int) ([]Reminder, error)
	// MarkSent marks the reminder sent; for a ritual it also schedules the next occurrence.
	MarkSent(ctx context.Context, id uuid.UUID) error
	// MarkBlocked marks the reminder sent and its user as having blocked the bot.
	MarkBlocked(ctx context.Context, id uuid.UUID) error
	Postpone(ctx context.Context, id uuid.UUID, until time.Time) error
}

const (
	batchSize  = 100
	retryDelay = time.Minute // after a failed send or a database error
)

// Scheduler delivers reminders. Create it with New, start it with Run.
type Scheduler struct {
	store  Store
	logger *slog.Logger
	now    func() time.Time
	wake   chan struct{}
}

// New returns a scheduler over store.
func New(store Store, logger *slog.Logger) *Scheduler {
	return &Scheduler{store: store, logger: logger, now: time.Now, wake: make(chan struct{}, 1)}
}

// Wake makes Run look for the nearest reminder again; call it after adding one.
// It never blocks.
func (s *Scheduler) Wake() {
	select {
	case s.wake <- struct{}{}:
	default: // a wake-up is already pending
	}
}

// Run delivers reminders through n until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context, n Notifier) {
	for {
		wait := s.tick(ctx, n)
		var timer *time.Timer
		var fire <-chan time.Time // nil: no reminder, sleep until Wake
		if wait >= 0 {
			timer = time.NewTimer(wait)
			fire = timer.C
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-fire:
		}
		if timer != nil {
			timer.Stop()
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// tick sends the due reminders and returns how long to sleep: until the nearest
// reminder, or -1 if there is none (sleep until Wake).
func (s *Scheduler) tick(ctx context.Context, n Notifier) time.Duration {
	if err := s.sendDue(ctx, n); err != nil {
		if ctx.Err() == nil {
			s.logger.Error("send due reminders", "err", err)
		}
		return retryDelay
	}
	at, ok, err := s.store.NextFireAt(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Error("find next reminder", "err", err)
		}
		return retryDelay
	}
	if !ok {
		return -1
	}
	return max(0, at.Sub(s.now()))
}

// sendDue delivers every due reminder. A database error stops it, so that
// a reminder that cannot be marked sent is not sent again and again.
func (s *Scheduler) sendDue(ctx context.Context, n Notifier) error {
	for {
		due, err := s.store.Due(ctx, s.now(), batchSize)
		if err != nil {
			return err
		}
		for _, r := range due {
			if err := s.deliver(ctx, n, r); err != nil {
				return err
			}
		}
		if len(due) < batchSize {
			return nil
		}
	}
}

// notify sends r and turns a panic into an error: the reminder stays due, so a panic
// would otherwise crash the process again on every restart.
func notify(ctx context.Context, n Notifier, r Reminder) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return n.Notify(ctx, r)
}

func (s *Scheduler) deliver(ctx context.Context, n Notifier, r Reminder) error {
	err := notify(ctx, n, r)
	switch {
	case err == nil:
		return s.store.MarkSent(ctx, r.ID)
	case errors.Is(err, ErrRecipientGone):
		s.logger.Info("user blocked the bot", "telegram_user_id", r.TelegramID)
		return s.store.MarkBlocked(ctx, r.ID)
	default:
		s.logger.Error("send reminder", "reminder_id", r.ID, "err", err)
		return s.store.Postpone(ctx, r.ID, s.now().Add(retryDelay))
	}
}
