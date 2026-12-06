package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/settings"
)

// Settings with /settings. Callback data:
//
//	"set:ls"          show the settings
//	"set:lang"        choose a language; "set:lang:<locale>" sets it
//	"set:tz"          choose a timezone; "set:tz:<IANA name>" sets it
//	"set:tzx"         ask to type a timezone (reply)
const settingsPrefix = "set:"

// popularTimezones are offered as buttons; any other IANA name can be typed.
var popularTimezones = []string{
	"Europe/Kaliningrad", "Europe/Moscow",
	"Europe/Samara", "Asia/Yekaterinburg",
	"Asia/Novosibirsk", "Asia/Tbilisi",
	"Asia/Yerevan", "Asia/Almaty",
	"Europe/Istanbul", "Europe/Berlin",
	"Europe/London", "UTC",
}

// Settings shows the user's language and timezone.
func (h *Handlers) Settings(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	r, err := h.settingsView(u, "")
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}

func (h *Handlers) settingsView(u identity.User, notice string) (Reply, error) {
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	text := i18n.T(u.Locale, i18n.SettingsTitle) + "\n\n" +
		fmt.Sprintf(i18n.T(u.Locale, i18n.SettingsLanguage), i18n.LanguageNames[u.Locale]) + "\n" +
		fmt.Sprintf(i18n.T(u.Locale, i18n.SettingsTimezone), u.Timezone, h.now().In(loc).Format("15:04"))
	if notice != "" {
		text = notice + "\n\n" + text
	}
	return Reply{Text: text, Keyboard: [][]Button{
		{{Text: i18n.T(u.Locale, i18n.LanguageButton), Data: settingsPrefix + "lang"}},
		{{Text: i18n.T(u.Locale, i18n.TimezoneButton), Data: settingsPrefix + "tz"}},
	}}, nil
}

// changeSettings handles the buttons of /settings.
func (h *Handlers) changeSettings(ctx context.Context, u identity.User, data string) (Response, error) {
	verb, arg, _ := strings.Cut(strings.TrimPrefix(data, settingsPrefix), ":")
	back := []Button{{Text: i18n.T(u.Locale, i18n.BackButton), Data: settingsPrefix + "ls"}}
	switch {
	case verb == "ls":
		return h.replaceSettingsView(u, "")
	case verb == "lang" && arg == "":
		row := make([]Button, 0, len(i18n.Locales))
		for _, l := range i18n.Locales {
			row = append(row, Button{Text: i18n.LanguageNames[l], Data: settingsPrefix + "lang:" + string(l)})
		}
		r := Reply{Text: i18n.ChooseLanguage, Keyboard: [][]Button{row, back}}
		return Response{Replace: &r}, nil
	case verb == "lang":
		locale, err := i18n.ParseLocale(arg)
		if err != nil {
			return Response{}, err
		}
		if err := h.settings.SetLocale(ctx, u.ID, locale); err != nil {
			return Response{}, err
		}
		u.Locale = locale
		return h.replaceSettingsView(u, i18n.T(u.Locale, i18n.LanguageChanged))
	case verb == "tz" && arg == "":
		var rows [][]Button
		for i, tz := range popularTimezones {
			if i%2 == 0 {
				rows = append(rows, nil)
			}
			rows[len(rows)-1] = append(rows[len(rows)-1], Button{Text: tz, Data: settingsPrefix + "tz:" + tz})
		}
		rows = append(rows, []Button{{Text: i18n.T(u.Locale, i18n.OtherTimezoneButton), Data: settingsPrefix + "tzx"}}, back)
		r := Reply{Text: i18n.T(u.Locale, i18n.ChooseTimezone), Keyboard: rows}
		return Response{Replace: &r}, nil
	case verb == "tz":
		if err := h.settings.SetTimezone(ctx, u.ID, arg); err != nil {
			return Response{}, err // the buttons only offer known timezones
		}
		u.Timezone = arg
		return h.replaceSettingsView(u, fmt.Sprintf(i18n.T(u.Locale, i18n.TimezoneChanged), arg))
	case verb == "tzx":
		if err := h.dialogs.Save(ctx, u.ID, Dialog{Step: stepTimezone}); err != nil {
			return Response{}, err
		}
		return send(promptFor(u, i18n.AskTimezone)), nil
	default:
		return Response{}, fmt.Errorf("unknown settings callback %q", data)
	}
}

func (h *Handlers) replaceSettingsView(u identity.User, notice string) (Response, error) {
	r, err := h.settingsView(u, notice)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}

// answerTimezone sets the timezone the user replied with.
func (h *Handlers) answerTimezone(ctx context.Context, u identity.User, name string) (Response, error) {
	err := h.settings.SetTimezone(ctx, u.ID, name)
	if errors.Is(err, settings.ErrUnknownTimezone) {
		return send(promptFor(u, i18n.BadTimezone)), nil // the dialog goes on: ask again
	}
	if err != nil {
		return Response{}, err
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	u.Timezone = name
	r, err := h.settingsView(u, fmt.Sprintf(i18n.T(u.Locale, i18n.TimezoneChanged), name))
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}
