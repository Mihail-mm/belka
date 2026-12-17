package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/google"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// CalendarSync reads the user's Google calendars at once (google.Puller).
type CalendarSync interface {
	// PullNow returns google.ErrNotConnected if the user has no working connection.
	PullNow(ctx context.Context, userID uuid.UUID) error
}

// SetCalendarSync turns on the calendar's "⟳" button. It is set after NewHandlers:
// the puller tells users about lost connections through the bot made of these handlers.
func (h *Handlers) SetCalendarSync(s CalendarSync) { h.calendarSync = s }

// syncPrefix is the callback data of the calendar's "⟳" button: "gs:<page>".
const syncPrefix = "gs:"

// syncRow is the calendar's "⟳ Update from Google" button, for a user with a connection.
func (h *Handlers) syncRow(ctx context.Context, u identity.User, page int) ([]Button, error) {
	if h.calendarSync == nil || h.google == nil {
		return nil, nil
	}
	_, connected, err := h.google.Connection(ctx, u.ID)
	if err != nil || !connected {
		return nil, err
	}
	return []Button{{Text: i18n.T(u.Locale, i18n.GoogleSyncButton), Data: syncPrefix + strconv.Itoa(page)}}, nil
}

// syncCalendar reads the user's Google calendars and shows the calendar page again.
func (h *Handlers) syncCalendar(ctx context.Context, u identity.User, data string) (Response, error) {
	page, err := strconv.Atoi(strings.TrimPrefix(data, syncPrefix))
	if err != nil || page < 0 || h.calendarSync == nil {
		return Response{}, fmt.Errorf("bad sync callback %q", data)
	}
	notice := i18n.T(u.Locale, i18n.GoogleSynced)
	err = h.calendarSync.PullNow(ctx, u.ID)
	if errors.Is(err, google.ErrNotConnected) {
		notice = i18n.T(u.Locale, i18n.GoogleSyncOff)
	} else if err != nil {
		return Response{}, err
	}
	r, err := h.listPage(ctx, u, viewCalendar, page)
	if err != nil {
		return Response{}, err
	}
	r.Text = notice + "\n\n" + r.Text
	return Response{Replace: &r}, nil
}
