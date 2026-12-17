package telegram

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/google"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

func (x *harness) settingsCmd() Response { return x.must(x.h.Settings(x.t.Context(), tgUser)) }

func TestSettingsView(t *testing.T) {
	x := newHarness(t) // now: 06.12.2026 15:00 in Asia/Tbilisi
	x.registered()
	r := last(x.settingsCmd())
	wantText(t, r, "Language: English")
	wantText(t, r, "Timezone: Asia/Tbilisi (now 15:00)")
	wantText(t, r, "Inbox processing: every day at 21:00")
	wantText(t, r, "Weekly review: Sunday, 18:00")
	wantText(t, r, "Morning agenda: every day at 08:00")
	wantText(t, r, "Evening agenda: every day at 21:00")
}

func TestChangeAgendaRituals(t *testing.T) {
	x := newHarness(t)
	u := x.registered()

	screen := x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.MorningButton)).Replace
	wantText(t, *screen, "Morning agenda: every day at 08:00")
	screen = x.press(*screen, "07:00").Replace
	if s := x.rituals(u.ID); s.MorningAt != (rituals.Clock{Hour: 7}) || s.EveningAt != (rituals.Clock{Hour: 21}) {
		t.Fatalf("schedule = %+v, want only the morning agenda at 07:00", s)
	}
	x.press(*screen, i18n.T(i18n.EN, i18n.TurnOffButton))
	if x.rituals(u.ID).MorningOn {
		t.Fatal("the morning agenda was not turned off")
	}

	screen = x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.EveningButton)).Replace
	x.press(*screen, i18n.T(i18n.EN, i18n.OtherTimeButton))
	x.answer("22:30")
	if s := x.rituals(u.ID); s.EveningAt != (rituals.Clock{Hour: 22, Minute: 30}) || !s.EveningOn {
		t.Fatalf("schedule = %+v, want the evening agenda at 22:30", s)
	}
}

func TestChangeLanguage(t *testing.T) {
	x := newHarness(t)
	x.registered()

	choice := x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.LanguageButton)).Replace
	r := x.press(*choice, "Русский").Replace

	if x.ids.users[tgUser].Locale != i18n.RU {
		t.Fatal("locale was not changed")
	}
	wantText(t, *r, i18n.T(i18n.RU, i18n.LanguageChanged))
	wantText(t, *r, "Язык: Русский") // the view is redrawn in the new language
}

func TestChooseTimezoneFromButtons(t *testing.T) {
	x := newHarness(t)
	x.registered()

	choice := x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.TimezoneButton)).Replace
	r := x.press(*choice, "Europe/Moscow").Replace

	if x.ids.users[tgUser].Timezone != "Europe/Moscow" {
		t.Fatal("timezone was not changed")
	}
	wantText(t, *r, fmt.Sprintf(i18n.T(i18n.EN, i18n.TimezoneChanged), "Europe/Moscow"))
	wantText(t, *r, "(now 14:00)") // 15:00 in Tbilisi is 14:00 in Moscow

	back := x.press(*choice, i18n.T(i18n.EN, i18n.BackButton)).Replace
	wantText(t, *back, i18n.T(i18n.EN, i18n.SettingsTitle))
}

func TestTypeTimezone(t *testing.T) {
	x := newHarness(t)
	u := x.registered()

	choice := x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.TimezoneButton)).Replace
	r := x.press(*choice, i18n.T(i18n.EN, i18n.OtherTimezoneButton))
	wantText(t, last(r), i18n.T(i18n.EN, i18n.AskTimezone))

	wantText(t, last(x.answer("Mars/Olympus")), i18n.T(i18n.EN, i18n.BadTimezone))
	r = x.answer("America/New_York")

	if x.ids.users[tgUser].Timezone != "America/New_York" {
		t.Fatal("timezone was not changed")
	}
	wantText(t, last(r), fmt.Sprintf(i18n.T(i18n.EN, i18n.TimezoneChanged), "America/New_York"))
	if _, open := x.dialogs.m[u.ID]; open {
		t.Fatal("dialog was not cleared")
	}
}

func TestPopularTimezonesAreValid(t *testing.T) {
	x := newHarness(t)
	x.registered()
	choice := x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.TimezoneButton)).Replace
	for _, tz := range popularTimezones {
		x.press(*choice, tz) // fails the test if the fake (time.LoadLocation) rejects it
	}
}

func (x *harness) rituals(u uuid.UUID) rituals.Schedule {
	x.t.Helper()
	s, err := x.set.Rituals(x.t.Context(), u)
	if err != nil {
		x.t.Fatal(err)
	}
	return s
}

func TestChangeDailyRitual(t *testing.T) {
	x := newHarness(t)
	u := x.registered()

	screen := x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.DailyButton)).Replace
	wantText(t, *screen, "Inbox processing: every day at 21:00")
	screen = x.press(*screen, "•21:00").Replace // the current hour is marked

	screen = x.press(*screen, "07:00").Replace
	if got := x.rituals(u.ID).DailyAt; got != (rituals.Clock{Hour: 7}) {
		t.Fatalf("daily time = %v, want 07:00", got)
	}
	wantText(t, *screen, "Inbox processing: every day at 07:00")

	screen = x.press(*screen, i18n.T(i18n.EN, i18n.TurnOffButton)).Replace
	if x.rituals(u.ID).DailyOn {
		t.Fatal("daily review was not turned off")
	}
	wantText(t, *screen, "Inbox processing: off")
	screen = x.press(*screen, i18n.T(i18n.EN, i18n.TurnOnButton)).Replace
	if s := x.rituals(u.ID); !s.DailyOn || s.DailyAt != (rituals.Clock{Hour: 7}) {
		t.Fatalf("after turning on: %+v, want on at 07:00", s)
	}

	// Choosing an hour turns a ritual on as well.
	x.press(*screen, i18n.T(i18n.EN, i18n.TurnOffButton))
	x.press(*screen, "08:00")
	if s := x.rituals(u.ID); !s.DailyOn || s.DailyAt != (rituals.Clock{Hour: 8}) {
		t.Fatalf("after choosing 08:00: %+v, want on at 08:00", s)
	}

	back := x.press(*screen, i18n.T(i18n.EN, i18n.BackButton)).Replace
	wantText(t, *back, "Inbox processing: every day at 08:00")
}

func TestChangeWeeklyRitual(t *testing.T) {
	x := newHarness(t)
	u := x.registered()

	screen := x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.WeeklyButton)).Replace
	wantText(t, *screen, "Weekly review: Sunday, 18:00")
	if screen.Keyboard[0][0].Text != "Mo" || screen.Keyboard[0][6].Text != "•Su" {
		t.Fatalf("day buttons = %v, want Mo … •Su", screen.Keyboard[0])
	}

	screen = x.press(*screen, "Fr").Replace
	screen = x.press(*screen, "09:00").Replace
	if s := x.rituals(u.ID); s.WeeklyDay != time.Friday || s.WeeklyAt != (rituals.Clock{Hour: 9}) || !s.DailyOn {
		t.Fatalf("schedule = %+v, want Friday 09:00 and the daily review untouched", s)
	}
	wantText(t, *screen, "Weekly review: Friday, 09:00")

	x.press(*screen, i18n.T(i18n.EN, i18n.TurnOffButton))
	if s := x.rituals(u.ID); s.WeeklyOn || !s.DailyOn {
		t.Fatalf("schedule = %+v, want only the weekly review off", s)
	}
}

func TestTypeRitualTime(t *testing.T) {
	x := newHarness(t)
	u := x.registered()

	for _, c := range []struct {
		button i18n.Key
		want   string
		at     func(rituals.Schedule) rituals.Clock
	}{
		{i18n.DailyButton, "Inbox processing: every day at 21:30", func(s rituals.Schedule) rituals.Clock { return s.DailyAt }},
		{i18n.WeeklyButton, "Weekly review: Sunday, 21:30", func(s rituals.Schedule) rituals.Clock { return s.WeeklyAt }},
	} {
		screen := x.press(last(x.settingsCmd()), i18n.T(i18n.EN, c.button)).Replace
		wantText(t, last(x.press(*screen, i18n.T(i18n.EN, i18n.OtherTimeButton))), i18n.T(i18n.EN, i18n.AskTime))

		wantText(t, last(x.answer("25:00")), i18n.T(i18n.EN, i18n.BadTime))
		r := x.answer("21:30")

		if got := c.at(x.rituals(u.ID)); got != (rituals.Clock{Hour: 21, Minute: 30}) {
			t.Fatalf("%s: time = %v, want 21:30", c.button, got)
		}
		wantText(t, last(r), c.want)
		if _, open := x.dialogs.m[u.ID]; open {
			t.Fatalf("%s: dialog was not cleared", c.button)
		}
	}
}

// fakeGoogle connects whoever asks for a link; the test connects users itself, like the OAuth callback would.
type fakeGoogle struct {
	connections    map[uuid.UUID]uuid.UUID // user ID → connection ID
	disconnected   []uuid.UUID             // connection IDs
	revokeManually bool
}

func newFakeGoogle() *fakeGoogle { return &fakeGoogle{connections: map[uuid.UUID]uuid.UUID{}} }

func (f *fakeGoogle) connect(userID uuid.UUID) { f.connections[userID] = uuid.New() }

func (f *fakeGoogle) ConnectURL(_ context.Context, userID uuid.UUID) (string, error) {
	return "https://example.com/connect?user=" + userID.String(), nil
}

func (f *fakeGoogle) Connection(_ context.Context, userID uuid.UUID) (uuid.UUID, bool, error) {
	id, ok := f.connections[userID]
	return id, ok, nil
}

func (f *fakeGoogle) Disconnect(_ context.Context, userID, accountID uuid.UUID) (bool, error) {
	if id, ok := f.connections[userID]; !ok || id != accountID {
		return false, google.ErrNotConnected
	}
	delete(f.connections, userID)
	f.disconnected = append(f.disconnected, accountID)
	return f.revokeManually, nil
}

func TestSettingsWithoutGoogle(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := last(x.settingsCmd())
	if strings.Contains(r.Text, "Google") {
		t.Fatalf("Google Calendar is off, but the settings mention it: %q", r.Text)
	}
	for _, row := range r.Keyboard {
		for _, b := range row {
			if b.Text == i18n.T(i18n.EN, i18n.GoogleButton) {
				t.Fatal("Google Calendar is off, but the settings offer it")
			}
		}
	}
}

func TestConnectGoogle(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	g := newFakeGoogle()
	x.h.google = g

	settings := last(x.settingsCmd())
	wantText(t, settings, "Google Calendar: not connected")
	screen := *x.press(settings, i18n.T(i18n.EN, i18n.GoogleButton)).Replace
	wantText(t, screen, i18n.T(i18n.EN, i18n.GoogleConnectHint))
	link := screen.Keyboard[0][0]
	if link.Text != i18n.T(i18n.EN, i18n.GoogleConnectButton) || link.URL != "https://example.com/connect?user="+u.ID.String() || link.Data != "" {
		t.Fatalf("connect button = %+v, want a link button", link)
	}

	g.connect(u.ID)
	wantText(t, last(x.settingsCmd()), "Google Calendar: connected")
}

func TestDisconnectGoogle(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	g := newFakeGoogle()
	g.connect(u.ID)
	connection := g.connections[u.ID]
	x.h.google = g

	screen := *x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.GoogleButton)).Replace
	wantText(t, screen, i18n.T(i18n.EN, i18n.GoogleConnectedHint))
	r := *x.press(screen, i18n.T(i18n.EN, i18n.GoogleDisconnectButton)).Replace

	if len(g.disconnected) != 1 || g.disconnected[0] != connection {
		t.Fatalf("disconnected = %v, want [%s]", g.disconnected, connection)
	}
	wantText(t, r, i18n.T(i18n.EN, i18n.GoogleDisconnected))
	wantText(t, r, "Google Calendar: not connected")
	if strings.Contains(r.Text, i18n.T(i18n.EN, i18n.GoogleRevokeManually)) {
		t.Fatal("asks to revoke by hand although Belka revoked the access")
	}
}

func TestOldDisconnectButtonKeepsNewConnection(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	g := newFakeGoogle()
	g.connect(u.ID)
	x.h.google = g

	// Two settings messages show the same connection; the first one disconnects it.
	first := *x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.GoogleButton)).Replace
	second := *x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.GoogleButton)).Replace
	x.press(first, i18n.T(i18n.EN, i18n.GoogleDisconnectButton))
	g.connect(u.ID)
	current := g.connections[u.ID]

	r := *x.press(second, i18n.T(i18n.EN, i18n.GoogleDisconnectButton)).Replace

	if g.connections[u.ID] != current {
		t.Fatal("an old button disconnected the new connection")
	}
	wantText(t, r, "Google Calendar: connected")
	if strings.Contains(r.Text, i18n.T(i18n.EN, i18n.GoogleDisconnected)) {
		t.Fatalf("an old button reports a disconnect: %q", r.Text)
	}
}

func TestDisconnectGoogleWithUnreadableToken(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	g := newFakeGoogle()
	g.connect(u.ID)
	g.revokeManually = true
	x.h.google = g

	screen := *x.press(last(x.settingsCmd()), i18n.T(i18n.EN, i18n.GoogleButton)).Replace
	r := *x.press(screen, i18n.T(i18n.EN, i18n.GoogleDisconnectButton)).Replace

	wantText(t, r, i18n.T(i18n.EN, i18n.GoogleRevokeManually))
	wantText(t, r, "Google Calendar: not connected") // and the link to connect again is offered
	wantText(t, *x.press(r, i18n.T(i18n.EN, i18n.GoogleButton)).Replace, i18n.T(i18n.EN, i18n.GoogleConnectHint))
}
