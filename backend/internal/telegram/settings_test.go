package telegram

import (
	"fmt"
	"testing"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

func (x *harness) settingsCmd() Response { return x.must(x.h.Settings(x.t.Context(), tgUser)) }

func TestSettingsView(t *testing.T) {
	x := newHarness(t) // now: 06.12.2026 15:00 in Asia/Tbilisi
	x.registered()
	r := last(x.settingsCmd())
	wantText(t, r, "Language: English")
	wantText(t, r, "Timezone: Asia/Tbilisi (now 15:00)")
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
