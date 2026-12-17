package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/google"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
	"github.com/Mihail-mm/belka/backend/internal/settings"
)

// Settings with /settings. Callback data:
//
//	"set:ls"          show the settings
//	"set:lang"        choose a language; "set:lang:<locale>" sets it
//	"set:tz"          choose a timezone; "set:tz:<IANA name>" sets it
//	"set:tzx"         ask to type a timezone (reply)
//	"set:dl"          daily inbox processing: "set:dl:<HH:MM>" sets the time (and turns it on),
//	                  "set:dl:on", "set:dl:off"; "set:dlx" asks to type the time (reply)
//	"set:wk"          weekly review: the same verbs as "dl", and "set:wd:<0-6>" sets the day (Sunday = 0)
//	"set:mn", "set:ev" the morning and evening agendas: the same verbs as "dl"
//	"set:gc"          Google Calendar: a link to connect it, or "set:gc:off:<connection ID>" to disconnect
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

// ritualHours are offered as buttons for ritual times; any other time can be typed.
const (
	firstRitualHour = 6
	lastRitualHour  = 23
	hoursPerRow     = 6
)

// weekOrder is the order of the day buttons: the week starts on Monday.
var weekOrder = []time.Weekday{
	time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday,
}

// ritual is one of the rituals in the settings: its verb in callback data,
// how to read and change it in the schedule, and its texts.
type ritual struct {
	verb   string // "dl", "wk", "mn" or "ev"
	step   inputStep
	title  i18n.Key
	choose i18n.Key
	on     func(*rituals.Schedule) *bool
	at     func(*rituals.Schedule) *rituals.Clock
}

var (
	dailyRitual = ritual{
		verb: "dl", step: stepDailyTime, title: i18n.SettingsDaily, choose: i18n.ChooseDailyTime,
		on: func(s *rituals.Schedule) *bool { return &s.DailyOn },
		at: func(s *rituals.Schedule) *rituals.Clock { return &s.DailyAt },
	}
	weeklyRitual = ritual{
		verb: "wk", step: stepWeeklyTime, title: i18n.SettingsWeekly, choose: i18n.ChooseWeeklyTime,
		on: func(s *rituals.Schedule) *bool { return &s.WeeklyOn },
		at: func(s *rituals.Schedule) *rituals.Clock { return &s.WeeklyAt },
	}
	morningRitual = ritual{
		verb: "mn", step: stepMorningTime, title: i18n.SettingsMorning, choose: i18n.ChooseMorningTime,
		on: func(s *rituals.Schedule) *bool { return &s.MorningOn },
		at: func(s *rituals.Schedule) *rituals.Clock { return &s.MorningAt },
	}
	eveningRitual = ritual{
		verb: "ev", step: stepEveningTime, title: i18n.SettingsEvening, choose: i18n.ChooseEveningTime,
		on: func(s *rituals.Schedule) *bool { return &s.EveningOn },
		at: func(s *rituals.Schedule) *rituals.Clock { return &s.EveningAt },
	}
	// settingsRituals are the rituals in the order of the settings, with their buttons.
	settingsRituals = []struct {
		ritual
		button i18n.Key
	}{
		{dailyRitual, i18n.DailyButton},
		{weeklyRitual, i18n.WeeklyButton},
		{morningRitual, i18n.MorningButton},
		{eveningRitual, i18n.EveningButton},
	}
)

// ritualOf returns the ritual with the verb, or nil.
func ritualOf(verb string) *ritual {
	for _, r := range settingsRituals {
		if r.verb == verb {
			return &r.ritual
		}
	}
	return nil
}

// describe is the ritual's line in the settings: "<title>: <when>".
func (r ritual) describe(l i18n.Locale, s rituals.Schedule) string {
	when := i18n.T(l, i18n.RitualOff)
	switch {
	case !*r.on(&s):
	case r.verb == weeklyRitual.verb:
		when = i18n.Weekdays[l][s.WeeklyDay] + ", " + s.WeeklyAt.String()
	default:
		when = fmt.Sprintf(i18n.T(l, i18n.DailyAt), *r.at(&s))
	}
	return fmt.Sprintf(i18n.T(l, r.title), when)
}

// Settings shows the user's language, timezone and rituals.
func (h *Handlers) Settings(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	r, err := h.settingsView(ctx, u, "")
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}

func (h *Handlers) settingsView(ctx context.Context, u identity.User, notice string) (Reply, error) {
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	sched, err := h.settings.Rituals(ctx, u.ID)
	if err != nil {
		return Reply{}, err
	}
	text := i18n.T(u.Locale, i18n.SettingsTitle) + "\n\n" +
		fmt.Sprintf(i18n.T(u.Locale, i18n.SettingsLanguage), i18n.LanguageNames[u.Locale]) + "\n" +
		fmt.Sprintf(i18n.T(u.Locale, i18n.SettingsTimezone), u.Timezone, h.now().In(loc).Format("15:04"))
	rows := [][]Button{
		{{Text: i18n.T(u.Locale, i18n.LanguageButton), Data: settingsPrefix + "lang"}},
		{{Text: i18n.T(u.Locale, i18n.TimezoneButton), Data: settingsPrefix + "tz"}},
	}
	for _, r := range settingsRituals {
		text += "\n" + r.describe(u.Locale, sched)
		rows = append(rows, []Button{{Text: i18n.T(u.Locale, r.button), Data: settingsPrefix + r.verb}})
	}
	if h.google != nil {
		_, connected, err := h.google.Connection(ctx, u.ID)
		if err != nil {
			return Reply{}, err
		}
		state := i18n.T(u.Locale, i18n.GoogleOff)
		if connected {
			state = i18n.T(u.Locale, i18n.GoogleOn)
		}
		text += "\n" + fmt.Sprintf(i18n.T(u.Locale, i18n.SettingsGoogle), state)
		rows = append(rows, []Button{{Text: i18n.T(u.Locale, i18n.GoogleButton), Data: settingsPrefix + "gc"}})
	}
	if notice != "" {
		text = notice + "\n\n" + text
	}
	return Reply{Text: text, Keyboard: rows}, nil
}

// changeSettings handles the buttons of /settings.
func (h *Handlers) changeSettings(ctx context.Context, u identity.User, data string) (Response, error) {
	verb, arg, _ := strings.Cut(strings.TrimPrefix(data, settingsPrefix), ":")
	back := []Button{{Text: i18n.T(u.Locale, i18n.BackButton), Data: settingsPrefix + "ls"}}
	switch {
	case verb == "ls":
		return h.replaceSettingsView(ctx, u, "")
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
		return h.replaceSettingsView(ctx, u, i18n.T(u.Locale, i18n.LanguageChanged))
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
		return h.replaceSettingsView(ctx, u, fmt.Sprintf(i18n.T(u.Locale, i18n.TimezoneChanged), arg))
	case verb == "tzx":
		if err := h.dialogs.Save(ctx, u.ID, Dialog{Step: stepTimezone}); err != nil {
			return Response{}, err
		}
		return send(promptFor(u, i18n.AskTimezone)), nil
	case ritualOf(verb) != nil:
		return h.changeRitual(ctx, u, *ritualOf(verb), arg)
	case verb == "gc" && h.google != nil:
		return h.changeGoogle(ctx, u, arg, back)
	case verb == "wd":
		day, err := strconv.Atoi(arg)
		if err != nil || day < 0 || day > 6 {
			return Response{}, fmt.Errorf("bad weekday in %q", data)
		}
		return h.replaceRitualView(ctx, u, weeklyRitual, func(s *rituals.Schedule) {
			s.WeeklyDay, s.WeeklyOn = time.Weekday(day), true
		})
	case strings.HasSuffix(verb, "x") && ritualOf(strings.TrimSuffix(verb, "x")) != nil:
		step := ritualOf(strings.TrimSuffix(verb, "x")).step
		if err := h.dialogs.Save(ctx, u.ID, Dialog{Step: step}); err != nil {
			return Response{}, err
		}
		return send(promptFor(u, i18n.AskTime)), nil
	default:
		return Response{}, fmt.Errorf("unknown settings callback %q", data)
	}
}

// changeGoogle shows the Google Calendar screen (arg == "") or disconnects the
// connection the screen was shown for (arg == "off:<connection ID>").
func (h *Handlers) changeGoogle(ctx context.Context, u identity.User, arg string, back []Button) (Response, error) {
	if arg != "" {
		return h.disconnectGoogle(ctx, u, arg)
	}
	accountID, connected, err := h.google.Connection(ctx, u.ID)
	if err != nil {
		return Response{}, err
	}
	if connected {
		r := Reply{Text: i18n.T(u.Locale, i18n.GoogleConnectedHint), Keyboard: [][]Button{
			{{Text: i18n.T(u.Locale, i18n.GoogleDisconnectButton), Data: settingsPrefix + "gc:off:" + accountID.String()}},
			back,
		}}
		return Response{Replace: &r}, nil
	}
	url, err := h.google.ConnectURL(ctx, u.ID)
	if err != nil {
		return Response{}, err
	}
	r := Reply{Text: i18n.T(u.Locale, i18n.GoogleConnectHint), Keyboard: [][]Button{
		{{Text: i18n.T(u.Locale, i18n.GoogleConnectButton), URL: url}},
		back,
	}}
	return Response{Replace: &r}, nil
}

func (h *Handlers) disconnectGoogle(ctx context.Context, u identity.User, arg string) (Response, error) {
	idText, ok := strings.CutPrefix(arg, "off:")
	if !ok {
		return Response{}, fmt.Errorf("unknown google settings arg %q", arg)
	}
	accountID, err := uuid.Parse(idText)
	if err != nil {
		return Response{}, fmt.Errorf("google connection id %q: %w", idText, err)
	}
	revokeManually, err := h.google.Disconnect(ctx, u.ID, accountID)
	if errors.Is(err, google.ErrNotConnected) {
		// A stale button: that connection is gone. Show what is connected now.
		return h.replaceSettingsView(ctx, u, "")
	}
	if err != nil {
		return Response{}, err
	}
	notice := i18n.T(u.Locale, i18n.GoogleDisconnected)
	if revokeManually {
		notice += "\n\n" + i18n.T(u.Locale, i18n.GoogleRevokeManually)
	}
	return h.replaceSettingsView(ctx, u, notice)
}

// changeRitual shows a ritual's screen (arg == ""), turns it on or off, or sets its time.
func (h *Handlers) changeRitual(ctx context.Context, u identity.User, r ritual, arg string) (Response, error) {
	switch arg {
	case "":
		return h.replaceRitualView(ctx, u, r, nil)
	case "on", "off":
		return h.replaceRitualView(ctx, u, r, func(s *rituals.Schedule) { *r.on(s) = arg == "on" })
	}
	at, err := rituals.ParseClock(arg)
	if err != nil {
		return Response{}, fmt.Errorf("ritual time %q: %w", arg, err) // the buttons only offer valid times
	}
	return h.replaceRitualView(ctx, u, r, func(s *rituals.Schedule) { *r.at(s), *r.on(s) = at, true })
}

// replaceRitualView applies change (if any) and shows the ritual's screen in place of the pressed one.
func (h *Handlers) replaceRitualView(ctx context.Context, u identity.User, r ritual, change func(*rituals.Schedule)) (Response, error) {
	view, err := h.ritualView(ctx, u, r, change)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &view}, nil
}

// ritualView applies change (if any) and renders the ritual's screen: its current
// setting, the day buttons (weekly), the hour buttons, typing another time, on/off.
func (h *Handlers) ritualView(ctx context.Context, u identity.User, r ritual, change func(*rituals.Schedule)) (Reply, error) {
	var (
		sched rituals.Schedule
		err   error
	)
	if change == nil {
		sched, err = h.settings.Rituals(ctx, u.ID)
	} else {
		sched, err = h.settings.ChangeRituals(ctx, u.ID, change)
	}
	if err != nil {
		return Reply{}, err
	}
	on, at := *r.on(&sched), *r.at(&sched)
	mark := func(selected bool, label string) string {
		if selected && on {
			return "•" + label
		}
		return label
	}

	var rows [][]Button
	if r.verb == weeklyRitual.verb {
		row := make([]Button, 0, len(weekOrder))
		for _, d := range weekOrder {
			row = append(row, Button{
				Text: mark(d == sched.WeeklyDay, i18n.WeekdaysShort[u.Locale][d]),
				Data: settingsPrefix + "wd:" + strconv.Itoa(int(d)),
			})
		}
		rows = append(rows, row)
	}
	for hour := firstRitualHour; hour <= lastRitualHour; hour++ {
		if (hour-firstRitualHour)%hoursPerRow == 0 {
			rows = append(rows, nil)
		}
		c := rituals.Clock{Hour: hour}
		rows[len(rows)-1] = append(rows[len(rows)-1], Button{
			Text: mark(c == at, c.String()),
			Data: settingsPrefix + r.verb + ":" + c.String(),
		})
	}
	toggle := Button{Text: i18n.T(u.Locale, i18n.TurnOffButton), Data: settingsPrefix + r.verb + ":off"}
	if !on {
		toggle = Button{Text: i18n.T(u.Locale, i18n.TurnOnButton), Data: settingsPrefix + r.verb + ":on"}
	}
	rows = append(rows,
		[]Button{{Text: i18n.T(u.Locale, i18n.OtherTimeButton), Data: settingsPrefix + r.verb + "x"}},
		[]Button{toggle},
		[]Button{{Text: i18n.T(u.Locale, i18n.BackButton), Data: settingsPrefix + "ls"}},
	)
	text := r.describe(u.Locale, sched) + "\n\n" + i18n.T(u.Locale, r.choose)
	return Reply{Text: text, Keyboard: rows}, nil
}

func (h *Handlers) replaceSettingsView(ctx context.Context, u identity.User, notice string) (Response, error) {
	r, err := h.settingsView(ctx, u, notice)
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
	r, err := h.settingsView(ctx, u, fmt.Sprintf(i18n.T(u.Locale, i18n.TimezoneChanged), name))
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}

// answerRitualTime sets the time of a ritual the user replied with and shows its screen.
func (h *Handlers) answerRitualTime(ctx context.Context, u identity.User, r ritual, text string) (Response, error) {
	at, err := rituals.ParseClock(text)
	if errors.Is(err, rituals.ErrBadClock) {
		return send(promptFor(u, i18n.BadTime)), nil // the dialog goes on: ask again
	}
	if err != nil {
		return Response{}, err
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	view, err := h.ritualView(ctx, u, r, func(s *rituals.Schedule) { *r.at(s), *r.on(s) = at, true })
	if err != nil {
		return Response{}, err
	}
	return send(view), nil
}
