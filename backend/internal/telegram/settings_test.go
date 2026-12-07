package telegram

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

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
