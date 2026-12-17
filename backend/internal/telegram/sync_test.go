package telegram

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/google"
)

// fakeSync pulls for users with a connection in its fakeGoogle.
type fakeSync struct {
	google *fakeGoogle
	pulled []uuid.UUID
}

func (s *fakeSync) PullNow(_ context.Context, userID uuid.UUID) error {
	if _, ok := s.google.connections[userID]; !ok {
		return google.ErrNotConnected
	}
	s.pulled = append(s.pulled, userID)
	return nil
}

func TestCalendarSyncButton(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	g := newFakeGoogle()
	sync := &fakeSync{google: g}
	x.h.google = g
	x.h.SetCalendarSync(sync)

	if hasButton(last(x.browse(viewCalendar)), "⟳ Update from Google") {
		t.Fatal("the button is shown without a connection")
	}
	if hasButton(last(x.browse(viewNext)), "⟳ Update from Google") {
		t.Fatal("the button is shown outside the calendar")
	}

	g.connect(u.ID)
	r := x.press(last(x.browse(viewCalendar)), "⟳ Update from Google")
	if len(sync.pulled) != 1 || sync.pulled[0] != u.ID || r.Replace == nil {
		t.Fatalf("pulled = %v, response = %+v", sync.pulled, r)
	}
	wantText(t, *r.Replace, "⟳ Updated from Google Calendar.")
	if !hasButton(*r.Replace, "⟳ Update from Google") {
		t.Fatal("the updated calendar lost the button")
	}

	// Disconnected after the list was shown.
	cal := last(x.browse(viewCalendar))
	delete(g.connections, u.ID)
	r = x.press(cal, "⟳ Update from Google")
	wantText(t, *r.Replace, "Google Calendar is not connected")
}
