// Package i18n holds user-facing texts in every supported language.
package i18n

import "fmt"

// Locale is a supported UI language.
type Locale string

// Supported locales.
const (
	RU Locale = "ru"
	EN Locale = "en"
)

// Locales lists every supported locale.
var Locales = []Locale{RU, EN}

// ParseLocale validates a locale code.
func ParseLocale(s string) (Locale, error) {
	for _, l := range Locales {
		if string(l) == s {
			return l, nil
		}
	}
	return "", fmt.Errorf("unsupported locale %q", s)
}

// Key identifies a text.
type Key string

// Text keys.
const (
	Welcome          Key = "welcome"
	Captured         Key = "captured"
	UnknownCommand   Key = "unknown_command"
	OnlyText         Key = "only_text"
	Supported        Key = "supported"
	VoiceProcessing  Key = "voice_processing"
	VoiceTranscribed Key = "voice_transcribed" // format: transcript
	VoiceFailed      Key = "voice_failed"
	VoiceTooLarge    Key = "voice_too_large"

	ContextHome     Key = "context_home"
	ContextWork     Key = "context_work"
	ContextCalls    Key = "context_calls"
	ContextInternet Key = "context_internet"
	Context15Min    Key = "context_15min"

	// Clarify flow.
	Yes           Key = "yes"
	No            Key = "no"
	QActionable   Key = "q_actionable"
	QUseful       Key = "q_useful"
	QMine         Key = "q_mine"
	QNow          Key = "q_now"
	QFixedDate    Key = "q_fixed_date"
	QSingleStep   Key = "q_single_step"
	QTwoMinutes   Key = "q_two_minutes"
	QDoItNow      Key = "q_do_it_now"
	DoneButton    Key = "done_button"
	LaterButton   Key = "later_button"
	AskContext    Key = "ask_context"
	AskWaitingFor Key = "ask_waiting_for"
	RetitleButton Key = "retitle_button"
	// The trash (/trash).
	Restored             Key = "restored"        // format: item content
	DeletedForever       Key = "deleted_forever" // format: item content
	ConfirmDeleteForever Key = "confirm_delete_forever"
	DeleteForeverButton  Key = "delete_forever_button"
	GooglePushPending    Key = "google_push_pending"
	AskTitle             Key = "ask_title"
	RepeatDaily          Key = "repeat_daily"
	RepeatWeekly         Key = "repeat_weekly"
	RepeatMonthly        Key = "repeat_monthly"
	RepeatStopped        Key = "repeat_stopped" // format: item content
	AskDate              Key = "ask_date"
	BadDate              Key = "bad_date"
	PastDate             Key = "past_date"
	AskExpected          Key = "ask_expected"      // by when the answer to a waiting item is expected
	AskExpectedDate      Key = "ask_expected_date" // the same, typed
	ExpectedTomorrow     Key = "expected_tomorrow"
	ExpectedIn3Days      Key = "expected_in_3_days"
	ExpectedInAWeek      Key = "expected_in_a_week"
	NoDateButton         Key = "no_date_button"
	OtherDateButton      Key = "other_date_button"
	AskOutcome           Key = "ask_outcome"
	AskPlan              Key = "ask_plan"
	AskFirstStep         Key = "ask_first_step"
	EmptyAnswer          Key = "empty_answer"
	CapturedNotAnswer    Key = "captured_not_answer" // text during a dialog that is not a reply to the question
	Moved                Key = "moved"               // format: item content, destination
	InboxEmpty           Key = "inbox_empty"
	AlreadySorted        Key = "already_sorted"
	ItemGone             Key = "item_gone"
	AskCaption           Key = "ask_caption"
	ClarifyStopped       Key = "clarify_stopped"

	// Lists.
	ListEmpty           Key = "list_empty"
	WaitingLine         Key = "waiting_line"          // format: content, who, since
	WaitingLineExpected Key = "waiting_line_expected" // format: content, who, since, expected by
	Completed           Key = "completed"             // format: item content
	NoNextAction        Key = "no_next_action"
	ReminderDue         Key = "reminder_due"       // format: date, content
	JoinCall            Key = "join_call"          // the button opening a Google event's video call
	FollowupDue         Key = "followup_due"       // format: expected by, content, who
	FollowupPostponed   Key = "followup_postponed" // format: date, content
	PostponeDay         Key = "postpone_day"
	Postpone3Days       Key = "postpone_3_days"
	PostponeWeek        Key = "postpone_week"

	// Contexts management.
	ContextsTitle    Key = "contexts_title"
	ContextsHint     Key = "contexts_hint"
	AddContextButton Key = "add_context_button"
	AskContextName   Key = "ask_context_name"
	AskContextRename Key = "ask_context_rename" // format: current name
	ContextNameBad   Key = "context_name_bad"
	ContextNameTaken Key = "context_name_taken"
	ContextAdded     Key = "context_added"      // format: name
	ContextRenamed   Key = "context_renamed"    // format: old name, new name
	AskDeleteContext Key = "ask_delete_context" // format: name
	ContextDeleted   Key = "context_deleted"    // format: name
	ContextInUse     Key = "context_in_use"     // format: name
	ContextLast      Key = "context_last"
	ContextsTooMany  Key = "contexts_too_many" // format: maximum

	// Settings.
	SettingsTitle       Key = "settings_title"
	SettingsLanguage    Key = "settings_language" // format: language name
	SettingsTimezone    Key = "settings_timezone" // format: timezone, local time
	LanguageButton      Key = "language_button"
	TimezoneButton      Key = "timezone_button"
	BackButton          Key = "back_button"
	ChooseTimezone      Key = "choose_timezone"
	OtherTimezoneButton Key = "other_timezone_button"
	AskTimezone         Key = "ask_timezone"
	BadTimezone         Key = "bad_timezone"
	LanguageChanged     Key = "language_changed"
	TimezoneChanged     Key = "timezone_changed" // format: timezone

	// Rituals: settings and reminders.
	SettingsDaily    Key = "settings_daily"  // format: DailyAt or RitualOff
	SettingsWeekly   Key = "settings_weekly" // format: "<weekday>, <time>" or RitualOff
	DailyAt          Key = "daily_at"        // format: time
	RitualOff        Key = "ritual_off"
	DailyButton      Key = "daily_button"
	WeeklyButton     Key = "weekly_button"
	ChooseDailyTime  Key = "choose_daily_time"
	ChooseWeeklyTime Key = "choose_weekly_time"
	OtherTimeButton  Key = "other_time_button"
	TurnOffButton    Key = "turn_off_button"
	TurnOnButton     Key = "turn_on_button"
	AskTime          Key = "ask_time"
	BadTime          Key = "bad_time"
	DailyNudge       Key = "daily_nudge" // format: number of Inbox items
	DailyNudgeEmpty  Key = "daily_nudge_empty"
	ProcessButton    Key = "process_button"
	WeeklyNudge      Key = "weekly_nudge"

	// Morning and evening agendas.
	SettingsMorning       Key = "settings_morning" // format: DailyAt or RitualOff
	SettingsEvening       Key = "settings_evening" // format: DailyAt or RitualOff
	MorningButton         Key = "morning_button"
	EveningButton         Key = "evening_button"
	ChooseMorningTime     Key = "choose_morning_time"
	ChooseEveningTime     Key = "choose_evening_time"
	AgendaMorning         Key = "agenda_morning" // format: day
	AgendaNothingToday    Key = "agenda_nothing_today"
	AgendaOverdue         Key = "agenda_overdue"
	AgendaWaiting         Key = "agenda_waiting"
	AgendaEvening         Key = "agenda_evening"
	AgendaDone            Key = "agenda_done" // format: count
	AgendaNothingDone     Key = "agenda_nothing_done"
	AgendaTomorrow        Key = "agenda_tomorrow" // format: day
	AgendaNothingTomorrow Key = "agenda_nothing_tomorrow"
	AgendaAllDay          Key = "agenda_all_day"
	AgendaPlanDone        Key = "agenda_plan_done"     // format: done, planned
	AgendaTime            Key = "agenda_time"          // format: duration
	AgendaTimerRunning    Key = "agenda_timer_running" // format: content, start time

	// The day plan and the time log (/today).
	TodayTitle        Key = "today_title" // format: day
	TodayEmpty        Key = "today_empty"
	TodayRunning      Key = "today_running" // format: content, duration
	TodayTotal        Key = "today_total"   // format: duration
	TimerStopped      Key = "timer_stopped" // format: content, duration
	StopButton        Key = "stop_button"
	PlanButton        Key = "plan_button"
	PlanMorningButton Key = "plan_morning_button"
	PlanPick          Key = "plan_pick"
	PlanNoNext        Key = "plan_no_next"
	PlanReady         Key = "plan_ready"
	LogTimeButton     Key = "log_time_button"
	AskSpent          Key = "ask_spent" // format: content
	SkipButton        Key = "skip_button"
	EnoughButton      Key = "enough_button"
	TimeLogged        Key = "time_logged"         // format: duration of the day
	SpentMinutes      Key = "spent_minutes"       // format: minutes
	SpentHours        Key = "spent_hours"         // format: hours
	SpentHoursMinutes Key = "spent_hours_minutes" // format: hours, minutes

	// Weekly review.
	CmdReview          Key = "cmd_review"
	ReviewHeader       Key = "review_header"   // format: step number, number of steps, step title
	ReviewPosition     Key = "review_position" // format: entry number, number of entries
	ReviewLast         Key = "review_last"     // format: date
	ReviewFirst        Key = "review_first"
	ReviewInbox        Key = "review_inbox" // format: number of items
	ReviewInboxEmpty   Key = "review_inbox_empty"
	ReviewCalendar     Key = "review_calendar"
	ReviewCalendarNone Key = "review_calendar_none"
	ReviewWaiting      Key = "review_waiting"
	ReviewSteps        Key = "review_steps" // format: number of next actions
	ReviewStuck        Key = "review_stuck"
	ReviewSomeday      Key = "review_someday"
	ReviewDone         Key = "review_done"
	ReviewDoneInbox    Key = "review_done_inbox" // format: number of items
	AskProjectStep     Key = "ask_project_step"
	StepAdded          Key = "step_added" // format: step
	ProjectDone        Key = "project_done"
	ProjectHasOpen     Key = "project_has_open"
	StartReviewButton  Key = "start_review_button"
	NextButton         Key = "next_button"
	SkipStepButton     Key = "skip_step_button"
	ReceivedButton     Key = "received_button"
	KeepWaitingButton  Key = "keep_waiting_button"
	AddStepButton      Key = "add_step_button"
	ProjectDoneButton  Key = "project_done_button"
	StartButton        Key = "start_button"
	TrashButton        Key = "trash_button"
	KeepButton         Key = "keep_button"

	// Google Calendar in /settings.
	SettingsGoogle         Key = "settings_google"
	GoogleOn               Key = "google_on"
	GoogleOff              Key = "google_off"
	GoogleButton           Key = "google_button"
	GoogleConnectHint      Key = "google_connect_hint"
	GoogleConnectedHint    Key = "google_connected_hint"
	GoogleConnectButton    Key = "google_connect_button"
	GoogleDisconnectButton Key = "google_disconnect_button"
	GoogleConnected        Key = "google_connected"
	GoogleDisconnected     Key = "google_disconnected"
	GoogleRevokeManually   Key = "google_revoke_manually"
	GoogleLost             Key = "google_lost"
	GoogleUntitled         Key = "google_untitled"
	GoogleSyncButton       Key = "google_sync_button"
	GoogleSynced           Key = "google_synced"
	GoogleSyncOff          Key = "google_sync_off"

	// Command menu; list commands use the Dest* names.
	CmdInbox  Key = "cmd_inbox"
	CmdCancel Key = "cmd_cancel"
	CmdHelp   Key = "cmd_help"
	CmdBoard  Key = "cmd_board"
	CmdToday  Key = "cmd_today"
	Help      Key = "help"

	// The web board.
	OpenBoard Key = "open_board"
	BoardText Key = "board_text"
	BoardOff  Key = "board_off"

	// Bot profile: the description is shown in an empty chat before Start, the short one on the profile page.
	BotDescription      Key = "bot_description"
	BotShortDescription Key = "bot_short_description"

	// Destinations shown in Moved, also list titles.
	DestInbox    Key = "dest_inbox"
	DestTrash    Key = "dest_trash"
	DestNotes    Key = "dest_notes"
	DestSomeday  Key = "dest_someday"
	DestDone     Key = "dest_done"
	DestNext     Key = "dest_next"
	DestWaiting  Key = "dest_waiting"
	DestCalendar Key = "dest_calendar"
	DestProject  Key = "dest_project"
)

// SkipAnswer skips an optional free-text answer (the project plan).
const SkipAnswer = "-"

// DefaultContexts are created for every new user, in this order.
var DefaultContexts = []Key{ContextHome, ContextWork, ContextCalls, ContextInternet, Context15Min}

// Texts shown before the user's locale is known: both languages at once.
const (
	ChooseLanguage = "Выберите язык / Choose your language"
	StartFirst     = "Нажмите /start, чтобы начать.\nPress /start to begin."
	InternalError  = "Что-то пошло не так, попробуйте ещё раз.\nSomething went wrong, please try again."
)

// LanguageNames are the labels of the language buttons.
var LanguageNames = map[Locale]string{RU: "Русский", EN: "English"}

// Weekdays and WeekdaysShort name the days of the week, indexed by time.Weekday (Sunday = 0).
var (
	Weekdays = map[Locale][7]string{
		RU: {"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"},
		EN: {"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
	}
	WeekdaysShort = map[Locale][7]string{
		RU: {"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"},
		EN: {"Su", "Mo", "Tu", "We", "Th", "Fr", "Sa"},
	}
)

var catalog = map[Locale]map[Key]string{
	RU: {
		Welcome:          "Готово! Пишите сюда всё, что приходит в голову, — я сохраню это во «Входящие». Разобрать их — /inbox, списки — в меню команд, как всё устроено — /help.",
		Captured:         "✓ Во входящих",
		UnknownCommand:   "Такой команды пока нет.",
		OnlyText:         "Пока я понимаю только текст. Голосовые — скоро.",
		Supported:        "Я понимаю текст, голосовые, фото, видео и пересланные сообщения.",
		VoiceProcessing:  "✓ Во входящих. Распознаю голосовое…",
		VoiceTranscribed: "✓ Распознано: %s",
		VoiceFailed:      "Не удалось распознать голосовое, оно не сохранено. Пришлите мысль текстом или запишите ещё раз.",
		VoiceTooLarge:    "Голосовое слишком большое (максимум 20 МБ). Отправьте более короткую запись.",
		ContextHome:      "Дом",
		ContextWork:      "Работа",
		ContextCalls:     "Звонки",
		ContextInternet:  "Интернет",
		Context15Min:     "15 минут",

		Yes:                  "Да",
		No:                   "Нет",
		QActionable:          "Это требует действий?",
		QUseful:              "Пригодится позже?",
		QMine:                "Это делаете вы?",
		QNow:                 "Это нужно делать сейчас, а не когда-нибудь?",
		QFixedDate:           "Есть точная дата или время?",
		QSingleStep:          "Это одно действие?",
		QTwoMinutes:          "Займёт меньше 2 минут?",
		QDoItNow:             "Сделайте прямо сейчас. Готово?",
		DoneButton:           "✓ Сделано",
		LaterButton:          "Позже",
		AskContext:           "Где это можно сделать? Выберите контекст:",
		AskWaitingFor:        "От кого ждёте? Напишите имя.",
		RetitleButton:        "✏️ Название",
		Restored:             "↩ «%s» снова во «Входящих».",
		DeletedForever:       "✕ «%s» удалено навсегда.",
		ConfirmDeleteForever: "Удалить «%s» навсегда? Вернуть будет нельзя.",
		DeleteForeverButton:  "✕ Удалить навсегда",
		GooglePushPending:    "Событие ещё удаляется из Google Календаря — попробуйте через минуту.",
		AskTitle:             "Напишите короткое название. Остальной текст уйдёт в описание.",
		RepeatDaily:          "каждый день",
		RepeatWeekly:         "каждую неделю",
		RepeatMonthly:        "каждый месяц",
		RepeatStopped:        "✕↻ «%s» больше не повторяется.",
		AskDate:              "Когда? Напишите дату: 25.12 или 25.12 14:30. Для повтора добавьте через запятую «каждый день», «каждую неделю» или «каждый месяц». Например: 25.12 14:30, каждую неделю. Следующая задача появится после выполнения.",
		BadDate:              "Не понял дату. Напишите так: 25.12 или 25.12 14:30",
		PastDate:             "Эта дата уже прошла. Напишите будущую.",
		AskExpected:          "К какому дню ждёте ответ?",
		AskExpectedDate:      "К какому дню? Напишите дату: 25.12",
		ExpectedTomorrow:     "Завтра",
		ExpectedIn3Days:      "Через 3 дня",
		ExpectedInAWeek:      "Через неделю",
		NoDateButton:         "Без даты",
		OtherDateButton:      "Другая дата…",
		AskOutcome:           "Это проект. Какой будет результат, когда он завершён?",
		AskPlan:              "Примерный план? Напишите его или отправьте «-», чтобы пропустить.",
		AskFirstStep:         "Какой первый шаг?",
		EmptyAnswer:          "Напишите ответ текстом.",
		CapturedNotAnswer:    "✓ Во входящих. Чтобы ответить на мой вопрос, ответьте (reply) на его сообщение.",
		Moved:                "✓ «%s» → %s",
		InboxEmpty:           "Входящие пусты 🎉",
		AlreadySorted:        "Это уже разобрано.",
		ItemGone:             "Этой записи больше нет.",
		AskCaption:           "Что это? Ответьте на это сообщение подписью — тогда запись попадёт в разбор.",
		ClarifyStopped:       "Разбор остановлен. Продолжить — /inbox",

		ListEmpty:           "Здесь пусто.",
		WaitingLine:         "%s — %s, с %s",
		WaitingLineExpected: "%s — %s, с %s, ждём к %s",
		Completed:           "✓ Выполнено: «%s»",
		NoNextAction:        "⚠ — нет следующего действия",
		ReminderDue:         "⏰ Напоминание: %s — %s",
		JoinCall:            "🎥 Подключиться",
		FollowupDue:         "⏳ Ждём к %s: %s — %s. Получено?",
		FollowupPostponed:   "⏰ Напомню %s: %s",
		PostponeDay:         "+1 день",
		Postpone3Days:       "+3 дня",
		PostponeWeek:        "+1 неделя",
		ContextsTitle:       "Контексты",
		ContextsHint:        "Нажмите на контекст, чтобы переименовать его, или на 🗑, чтобы удалить.",
		AddContextButton:    "＋ Добавить",
		AskContextName:      "Как назвать новый контекст? Например: Магазин, Компьютер.",
		AskContextRename:    "Новое название для «%s»?",
		ContextNameBad:      "Название должно быть от 1 до 64 символов. Напишите другое.",
		ContextNameTaken:    "Такой контекст уже есть. Напишите другое название.",
		ContextAdded:        "✓ Добавлен контекст «%s»",
		ContextRenamed:      "✓ «%s» → «%s»",
		AskDeleteContext:    "Удалить контекст «%s»?",
		ContextDeleted:      "✓ Контекст «%s» удалён",
		ContextInUse:        "«%s» нужен открытым действиям. Сначала выполните их.",
		ContextLast:         "Это последний контекст, его нельзя удалить.",
		ContextsTooMany:     "Контекстов уже %d, больше добавить нельзя.",
		SettingsTitle:       "Настройки",
		SettingsLanguage:    "Язык: %s",
		SettingsTimezone:    "Часовой пояс: %s (сейчас %s)",
		LanguageButton:      "🌐 Язык",
		TimezoneButton:      "🕒 Часовой пояс",
		BackButton:          "← Назад",
		ChooseTimezone:      "Выберите часовой пояс или нажмите «Другой», чтобы ввести свой.",
		OtherTimezoneButton: "Другой…",
		AskTimezone:         "Напишите часовой пояс в формате Регион/Город, например Europe/Moscow или Asia/Almaty.",
		BadTimezone:         "Не знаю такого часового пояса. Напишите в формате Регион/Город, например Europe/Moscow.",
		LanguageChanged:     "✓ Язык: Русский",
		TimezoneChanged:     "✓ Часовой пояс: %s",
		SettingsDaily:       "Разбор входящих: %s",
		SettingsWeekly:      "Еженедельный обзор: %s",
		DailyAt:             "каждый день в %s",
		RitualOff:           "выключен",
		DailyButton:         "🧹 Разбор входящих",
		WeeklyButton:        "🔍 Еженедельный обзор",
		ChooseDailyTime:     "Когда напоминать разобрать входящие? Выберите час или нажмите «Другое время».",
		ChooseWeeklyTime:    "Выберите день и час еженедельного обзора или нажмите «Другое время».",
		OtherTimeButton:     "Другое время…",
		TurnOffButton:       "🔕 Выключить",
		TurnOnButton:        "🔔 Включить",

		SettingsGoogle:         "Google Calendar: %s",
		GoogleOn:               "подключён",
		GoogleOff:              "не подключён",
		GoogleButton:           "📅 Google Calendar",
		GoogleConnectHint:      "Подключите Google Calendar: записи «Календаря» появятся в отдельном календаре «Belka», а события вашего основного календаря я буду показывать и напоминать о них, не меняя их. Ссылка действует 10 минут.",
		GoogleConnectedHint:    "Google Calendar подключён. Записи «Календаря» попадают в календарь «Belka» в Google.",
		GoogleConnectButton:    "🔗 Подключить",
		GoogleDisconnectButton: "Отключить",
		GoogleConnected:        "✓ Google Calendar подключён: в нём появился календарь «Belka».",
		GoogleDisconnected:     "✓ Google Calendar отключён. Календарь «Belka» остался в Google — удалите его там, если он не нужен.",
		GoogleLost:             "⚠ Google Calendar отключён: Belka больше не может писать в календарь «Belka» — доступ отозван или календарь удалён. Записи «Календаря» остались в Belka. Чтобы подключить снова, откройте /settings.",
		GoogleRevokeManually:   "⚠ Отозвать доступ Belka автоматически не получилось: сохранённый ключ доступа больше не читается. Удалите Belka вручную на https://myaccount.google.com/connections — после этого можно подключиться заново.",
		GoogleUntitled:         "(без названия)",
		GoogleSyncButton:       "⟳ Обновить из Google",
		GoogleSynced:           "⟳ Обновлено из Google Calendar.",
		GoogleSyncOff:          "Google Calendar не подключён — подключите его в /settings.",

		AskTime:         "Напишите время в формате ЧЧ:ММ, например 21:30.",
		BadTime:         "Не понял время. Напишите в формате ЧЧ:ММ, например 21:30.",
		DailyNudge:      "🧹 Пора разобрать входящие. Во входящих: %d.",
		DailyNudgeEmpty: "🧹 Входящие пусты — отлично! Если что-то крутится в голове, напишите мне.",

		SettingsMorning:       "Утренняя сводка: %s",
		SettingsEvening:       "Вечерняя сводка: %s",
		MorningButton:         "☀️ Утренняя сводка",
		EveningButton:         "🌙 Вечерняя сводка",
		ChooseMorningTime:     "Когда присылать утреннюю сводку: календарь на сегодня, просроченное и ожидаемые ответы? Выберите час или нажмите «Другое время».",
		ChooseEveningTime:     "Когда присылать вечернюю сводку: что сделано сегодня и календарь на завтра? Выберите час или нажмите «Другое время».",
		AgendaMorning:         "☀️ Доброе утро! Сегодня, %s:",
		AgendaNothingToday:    "В календаре на сегодня ничего нет.",
		AgendaOverdue:         "⚠ Просрочено:",
		AgendaWaiting:         "⏳ Ждём ответа:",
		AgendaEvening:         "🌙 Итоги дня",
		AgendaDone:            "✓ Сделано сегодня: %d",
		AgendaNothingDone:     "Сегодня ничего не отмечено сделанным.",
		AgendaTomorrow:        "📅 Завтра, %s:",
		AgendaNothingTomorrow: "На завтра в календаре ничего нет.",
		AgendaAllDay:          "весь день",
		AgendaPlanDone:        "📋 План: сделано %d из %d",
		AgendaTime:            "⏱ Время за день: %s",
		AgendaTimerRunning:    "⏱ Таймер всё ещё идёт: %s (с %s). Остановите его в /today.",

		TodayTitle:          "📋 Сегодня, %s",
		TodayEmpty:          "В плане пока ничего нет. Нажмите «📝 Выбрать дела», чтобы взять следующие действия на сегодня.",
		TodayRunning:        "⏱ Идёт: %s — %s",
		TodayTotal:          "⏱ За день: %s",
		TimerStopped:        "⏹ Записано: %s — %s",
		StopButton:          "⏹ Стоп",
		PlanButton:          "📝 Выбрать дела",
		PlanMorningButton:   "📝 Выбрать дела на сегодня",
		PlanPick:            "📝 Что сделаете сегодня? Отметьте дела кнопками.",
		PlanNoNext:          "Следующих действий нет — сначала разберите входящие: /inbox.",
		PlanReady:           "Готово →",
		LogTimeButton:       "⏱ Записать время",
		AskSpent:            "⏱ Сколько времени заняло «%s»?",
		SkipButton:          "Пропустить",
		EnoughButton:        "Хватит",
		TimeLogged:          "✓ Время записано. За день: %s.",
		SpentMinutes:        "%d мин",
		SpentHours:          "%d ч",
		SpentHoursMinutes:   "%d ч %d мин",
		ProcessButton:       "Разобрать",
		WeeklyNudge:         "🔍 Пора сделать еженедельный обзор.",
		CmdReview:           "Еженедельный обзор",
		ReviewHeader:        "🔍 Обзор · шаг %d из %d · %s",
		ReviewPosition:      "(%d из %d)",
		ReviewLast:          "Прошлый обзор: %s.",
		ReviewFirst:         "Это ваш первый обзор.",
		ReviewInbox:         "Во входящих: %d. Разберите их, чтобы в голове ничего не висело.",
		ReviewInboxEmpty:    "Входящие пусты ✓",
		ReviewCalendar:      "Ближайшие две недели и просроченное. Нужно к чему-то подготовиться?",
		ReviewCalendarNone:  "В ближайшие две недели ничего нет.",
		ReviewWaiting:       "Ответ получен или пора напомнить?",
		ReviewSteps:         "Следующих действий: %d.",
		ReviewStuck:         "⚠ Нет следующего действия — проект стоит на месте.",
		ReviewSomeday:       "Пора взяться?",
		ReviewDone:          "✓ Обзор завершён. Хорошей недели!",
		ReviewDoneInbox:     "Во входящих осталось: %d — разберите их: /inbox",
		AskProjectStep:      "Какой следующий шаг в этом проекте? Одно конкретное действие.",
		StepAdded:           "✓ Шаг добавлен: «%s»",
		ProjectDone:         "✓ Проект завершён",
		ProjectHasOpen:      "У проекта есть незавершённые шаги — сначала выполните их.",
		StartReviewButton:   "Начать обзор",
		NextButton:          "Дальше →",
		SkipStepButton:      "Пропустить шаг ⇥",
		ReceivedButton:      "✓ Получено",
		KeepWaitingButton:   "Ждать дальше →",
		AddStepButton:       "➕ Следующий шаг",
		ProjectDoneButton:   "✓ Проект завершён",
		StartButton:         "▶ В работу",
		TrashButton:         "🗑 Удалить",
		KeepButton:          "Оставить →",
		CmdInbox:            "Разобрать входящие",
		CmdCancel:           "Остановить разбор",
		CmdHelp:             "Как пользоваться",
		CmdBoard:            "Доска со всеми списками",
		CmdToday:            "План на сегодня и хронометраж",
		OpenBoard:           "📋 Открыть доску",
		BoardText:           "Все списки на одной доске: карточки с фото и видео, комментарии, теги, перетаскивание между списками.",
		BoardOff:            "Доска пока не подключена.",
		BotDescription:      "Белка — личный помощник по методу GTD. Пишите или надиктовывайте всё, что приходит в голову, — я сохраню это во «Входящие». Потом помогу разобрать: следующие действия по контекстам, проекты, ожидание, календарь с напоминаниями и еженедельный обзор. Нажмите «Старт», чтобы начать.",
		BotShortDescription: "Личный GTD-помощник: записывайте мысли текстом или голосом, разбирайте их по спискам и ничего не забывайте.",
		Help: `Белка помогает выкинуть всё из головы и ничего не забыть.

1. Записывайте. Текст, голосовое, фото, видео или пересланное сообщение сразу попадает во «Входящие» — без вопросов. Фото без подписи я попрошу подписать.
2. Разбирайте. /inbox показывает записи по одной; на вопросы отвечайте кнопками. Каждая запись уходит в свой список: корзина, заметки, когда-нибудь, следующие действия (с контекстом), ожидание (кого ждём и к какому дню), календарь или проект.
3. Делайте. /next — следующие действия по контекстам, /calendar, /waiting, /projects, /someday, /notes — остальные списки, /trash — корзина. ✓ отмечает сделанное. /board открывает все списки на одной доске.
   /today — план на сегодня: утром выберите дела, ▶ запускает таймер, ⏹ останавливает; вечером я покажу план и факт и спрошу, сколько заняло сделанное.
4. Оглядывайтесь. Вечером я напомню разобрать «Входящие», раз в неделю — провести обзор (/review). Время, язык и часовой пояс — в /settings, контексты — в /contexts.

Если я задал вопрос, отвечайте на него через «Ответить» — иначе текст попадёт во «Входящие». /cancel прерывает разбор.`,

		DestInbox:    "Входящие",
		DestTrash:    "Корзина",
		DestNotes:    "Заметки",
		DestSomeday:  "Когда-нибудь",
		DestDone:     "Сделано",
		DestNext:     "Следующие действия",
		DestWaiting:  "Ожидание",
		DestCalendar: "Календарь",
		DestProject:  "Проекты",
	},
	EN: {
		Welcome:          "All set! Send me anything that comes to mind — I'll keep it in your Inbox. Sort it out with /inbox; your lists are in the command menu, and /help explains how it all works.",
		Captured:         "✓ In your inbox",
		UnknownCommand:   "No such command yet.",
		OnlyText:         "For now I only understand text. Voice messages are coming soon.",
		Supported:        "I understand text, voice, photo, video and forwarded messages.",
		VoiceProcessing:  "✓ In your inbox. Transcribing your voice message…",
		VoiceTranscribed: "✓ Transcribed: %s",
		VoiceFailed:      "I couldn't transcribe the voice message, so it was not saved. Please send the thought as text or record it again.",
		VoiceTooLarge:    "That voice message is too large (20 MB maximum). Please send a shorter recording.",
		ContextHome:      "Home",
		ContextWork:      "Work",
		ContextCalls:     "Calls",
		ContextInternet:  "Internet",
		Context15Min:     "15 minutes",

		Yes:                  "Yes",
		No:                   "No",
		QActionable:          "Is it actionable?",
		QUseful:              "Will it be useful later?",
		QMine:                "Is it yours to do?",
		QNow:                 "Is it for now rather than someday?",
		QFixedDate:           "Is there a fixed date or time?",
		QSingleStep:          "Is it a single action?",
		QTwoMinutes:          "Will it take less than 2 minutes?",
		QDoItNow:             "Do it right now. Done?",
		DoneButton:           "✓ Done",
		LaterButton:          "Later",
		AskContext:           "Where can it be done? Choose a context:",
		AskWaitingFor:        "Who are you waiting for? Type a name.",
		RetitleButton:        "✏️ Title",
		Restored:             "↩ “%s” is back in the Inbox.",
		DeletedForever:       "✕ “%s” is deleted for good.",
		ConfirmDeleteForever: "Delete “%s” for good? It cannot be brought back.",
		DeleteForeverButton:  "✕ Delete for good",
		GooglePushPending:    "The event is still being deleted from Google Calendar — try again in a minute.",
		AskTitle:             "Type a short title. The rest of the text goes to the description.",
		RepeatDaily:          "daily",
		RepeatWeekly:         "weekly",
		RepeatMonthly:        "monthly",
		RepeatStopped:        "✕↻ “%s” no longer repeats.",
		AskDate:              "When? Type 25.12 or 25.12 14:30. To repeat, add daily, weekly or monthly after a comma. Example: 25.12 14:30, weekly. The next task appears on completion.",
		BadDate:              "I didn't get the date. Type it as day.month: 25.12 or 25.12 14:30",
		PastDate:             "That date has passed. Type a future one.",
		AskExpected:          "By when do you expect it?",
		AskExpectedDate:      "By which day? Type a date as day.month: 25.12",
		ExpectedTomorrow:     "Tomorrow",
		ExpectedIn3Days:      "In 3 days",
		ExpectedInAWeek:      "In a week",
		NoDateButton:         "No date",
		OtherDateButton:      "Other date…",
		AskOutcome:           "It's a project. What does done look like?",
		AskPlan:              "A rough plan? Type it or send “-” to skip.",
		AskFirstStep:         "What is the first step?",
		EmptyAnswer:          "Please type your answer.",
		CapturedNotAnswer:    "✓ In your inbox. To answer my question, reply to its message.",
		Moved:                "✓ “%s” → %s",
		InboxEmpty:           "Inbox zero 🎉",
		AlreadySorted:        "This has already been sorted.",
		ItemGone:             "This item no longer exists.",
		AskCaption:           "What is it? Reply to this message with a caption, and the item will be ready to clarify.",
		ClarifyStopped:       "Sorting stopped. Resume with /inbox",

		ListEmpty:           "Nothing here.",
		WaitingLine:         "%s — %s, since %s",
		WaitingLineExpected: "%s — %s, since %s, expected by %s",
		Completed:           "✓ Done: “%s”",
		NoNextAction:        "⚠ — no next action",
		ReminderDue:         "⏰ Reminder: %s — %s",
		JoinCall:            "🎥 Join the call",
		FollowupDue:         "⏳ Expected by %s: %s — %s. Received?",
		FollowupPostponed:   "⏰ I'll remind you on %s: %s",
		PostponeDay:         "+1 day",
		Postpone3Days:       "+3 days",
		PostponeWeek:        "+1 week",
		ContextsTitle:       "Contexts",
		ContextsHint:        "Tap a context to rename it, or 🗑 to delete it.",
		AddContextButton:    "＋ Add",
		AskContextName:      "What should the new context be called? For example: Shop, Computer.",
		AskContextRename:    "New name for “%s”?",
		ContextNameBad:      "The name must be 1 to 64 characters. Type another one.",
		ContextNameTaken:    "You already have this context. Type another name.",
		ContextAdded:        "✓ Context “%s” added",
		ContextRenamed:      "✓ “%s” → “%s”",
		AskDeleteContext:    "Delete the context “%s”?",
		ContextDeleted:      "✓ Context “%s” deleted",
		ContextInUse:        "“%s” is used by open next actions. Complete them first.",
		ContextLast:         "This is your last context, it cannot be deleted.",
		ContextsTooMany:     "You already have %d contexts, no more can be added.",
		SettingsTitle:       "Settings",
		SettingsLanguage:    "Language: %s",
		SettingsTimezone:    "Timezone: %s (now %s)",
		LanguageButton:      "🌐 Language",
		TimezoneButton:      "🕒 Timezone",
		BackButton:          "← Back",
		ChooseTimezone:      "Choose your timezone, or tap “Other” to type yours.",
		OtherTimezoneButton: "Other…",
		AskTimezone:         "Type your timezone as Region/City, for example Europe/London or America/New_York.",
		BadTimezone:         "I don't know this timezone. Type it as Region/City, for example Europe/London.",
		LanguageChanged:     "✓ Language: English",
		TimezoneChanged:     "✓ Timezone: %s",
		SettingsDaily:       "Inbox processing: %s",
		SettingsWeekly:      "Weekly review: %s",
		DailyAt:             "every day at %s",
		RitualOff:           "off",
		DailyButton:         "🧹 Inbox processing",
		WeeklyButton:        "🔍 Weekly review",
		ChooseDailyTime:     "When should I remind you to process the inbox? Choose an hour or tap “Other time”.",
		ChooseWeeklyTime:    "Choose the day and hour of your weekly review, or tap “Other time”.",
		OtherTimeButton:     "Other time…",
		TurnOffButton:       "🔕 Turn off",
		TurnOnButton:        "🔔 Turn on",

		SettingsGoogle:         "Google Calendar: %s",
		GoogleOn:               "connected",
		GoogleOff:              "not connected",
		GoogleButton:           "📅 Google Calendar",
		GoogleConnectHint:      "Connect Google Calendar: your Calendar items will appear in a separate «Belka» calendar, and I'll show the events of your main calendar and remind you about them without changing them. The link is valid for 10 minutes.",
		GoogleConnectedHint:    "Google Calendar is connected. Your Calendar items go to the «Belka» calendar in Google.",
		GoogleConnectButton:    "🔗 Connect",
		GoogleDisconnectButton: "Disconnect",
		GoogleConnected:        "✓ Google Calendar connected: it now has a «Belka» calendar.",
		GoogleDisconnected:     "✓ Google Calendar disconnected. The «Belka» calendar stays in Google — delete it there if you don't need it.",
		GoogleLost:             "⚠ Google Calendar is disconnected: Belka can no longer write to the «Belka» calendar — the access was revoked or the calendar deleted. Your Calendar items stay in Belka. To connect again, open /settings.",
		GoogleRevokeManually:   "⚠ I couldn't revoke Belka's access automatically: the stored access key can no longer be read. Remove Belka at https://myaccount.google.com/connections — then you can connect again.",
		GoogleUntitled:         "(no title)",
		GoogleSyncButton:       "⟳ Update from Google",
		GoogleSynced:           "⟳ Updated from Google Calendar.",
		GoogleSyncOff:          "Google Calendar is not connected — connect it in /settings.",

		AskTime:         "Type the time as HH:MM, for example 21:30.",
		BadTime:         "I didn't get the time. Type it as HH:MM, for example 21:30.",
		DailyNudge:      "🧹 Time to process your inbox. Items in it: %d.",
		DailyNudgeEmpty: "🧹 Your inbox is empty — well done! If something is on your mind, write it to me.",

		SettingsMorning:       "Morning agenda: %s",
		SettingsEvening:       "Evening agenda: %s",
		MorningButton:         "☀️ Morning agenda",
		EveningButton:         "🌙 Evening agenda",
		ChooseMorningTime:     "When should I send the morning agenda: today's calendar, overdue items and expected answers? Choose an hour or tap “Other time”.",
		ChooseEveningTime:     "When should I send the evening agenda: what you did today and tomorrow's calendar? Choose an hour or tap “Other time”.",
		AgendaMorning:         "☀️ Good morning! Today, %s:",
		AgendaNothingToday:    "Nothing in the calendar today.",
		AgendaOverdue:         "⚠ Overdue:",
		AgendaWaiting:         "⏳ Answers expected:",
		AgendaEvening:         "🌙 The day in review",
		AgendaDone:            "✓ Done today: %d",
		AgendaNothingDone:     "Nothing was marked done today.",
		AgendaTomorrow:        "📅 Tomorrow, %s:",
		AgendaNothingTomorrow: "Nothing in the calendar tomorrow.",
		AgendaAllDay:          "all day",
		AgendaPlanDone:        "📋 Plan: %d of %d done",
		AgendaTime:            "⏱ Time today: %s",
		AgendaTimerRunning:    "⏱ The timer is still running: %s (since %s). Stop it in /today.",

		TodayTitle:          "📋 Today, %s",
		TodayEmpty:          "Nothing planned yet. Tap “📝 Choose tasks” to pick next actions for today.",
		TodayRunning:        "⏱ Running: %s — %s",
		TodayTotal:          "⏱ Today: %s",
		TimerStopped:        "⏹ Logged: %s — %s",
		StopButton:          "⏹ Stop",
		PlanButton:          "📝 Choose tasks",
		PlanMorningButton:   "📝 Choose today's tasks",
		PlanPick:            "📝 What will you do today? Mark tasks with the buttons.",
		PlanNoNext:          "No next actions — sort your inbox first: /inbox.",
		PlanReady:           "Done →",
		LogTimeButton:       "⏱ Log time",
		AskSpent:            "⏱ How long did “%s” take?",
		SkipButton:          "Skip",
		EnoughButton:        "Enough",
		TimeLogged:          "✓ Time logged. Today: %s.",
		SpentMinutes:        "%d min",
		SpentHours:          "%d h",
		SpentHoursMinutes:   "%d h %d min",
		ProcessButton:       "Process",
		WeeklyNudge:         "🔍 Time for your weekly review.",
		CmdReview:           "Weekly review",
		ReviewHeader:        "🔍 Review · step %d of %d · %s",
		ReviewPosition:      "(%d of %d)",
		ReviewLast:          "Last review: %s.",
		ReviewFirst:         "This is your first review.",
		ReviewInbox:         "Items in the inbox: %d. Process them so nothing stays on your mind.",
		ReviewInboxEmpty:    "The inbox is empty ✓",
		ReviewCalendar:      "The next two weeks and anything overdue. Anything to prepare for?",
		ReviewCalendarNone:  "Nothing in the next two weeks.",
		ReviewWaiting:       "Received, or time to follow up?",
		ReviewSteps:         "Next actions: %d.",
		ReviewStuck:         "⚠ No next action — the project is stuck.",
		ReviewSomeday:       "Time to start it?",
		ReviewDone:          "✓ Review done. Have a good week!",
		ReviewDoneInbox:     "Still in the inbox: %d — process them: /inbox",
		AskProjectStep:      "What is the next step of this project? One concrete action.",
		StepAdded:           "✓ Step added: “%s”",
		ProjectDone:         "✓ Project done",
		ProjectHasOpen:      "The project has open steps — complete them first.",
		StartReviewButton:   "Start review",
		NextButton:          "Next →",
		SkipStepButton:      "Skip step ⇥",
		ReceivedButton:      "✓ Received",
		KeepWaitingButton:   "Keep waiting →",
		AddStepButton:       "➕ Next step",
		ProjectDoneButton:   "✓ Project done",
		StartButton:         "▶ Start",
		TrashButton:         "🗑 Delete",
		KeepButton:          "Keep →",
		CmdInbox:            "Sort the inbox",
		CmdCancel:           "Stop sorting",
		CmdHelp:             "How to use",
		CmdBoard:            "The board with all lists",
		CmdToday:            "Today's plan and time log",
		OpenBoard:           "📋 Open the board",
		BoardText:           "All your lists on one board: cards with photos and videos, comments, tags, drag and drop between lists.",
		BoardOff:            "The board is not set up yet.",
		BotDescription:      "Belka is a personal assistant for the GTD method. Type or dictate anything that comes to mind — I'll keep it in your Inbox. Then I'll help you sort it: next actions by context, projects, waiting for, a calendar with reminders and a weekly review. Press Start to begin.",
		BotShortDescription: "Personal GTD assistant: capture thoughts by text or voice, sort them into lists and forget nothing.",
		Help: `Belka helps you get everything out of your head and forget nothing.

1. Capture. Text, voice, photos, videos and forwarded messages go straight to your Inbox — no questions asked. If a photo has no caption, I'll ask for one.
2. Sort. /inbox shows the items one by one; answer the questions with buttons. Each item goes to its list: trash, notes, someday, next actions (with a context), waiting (for whom and by when), calendar or a project.
3. Do. /next shows next actions by context; /calendar, /waiting, /projects, /someday and /notes are the other lists, /trash is the trash. ✓ marks things done. /board opens all lists on one board.
   /today is the day plan: pick tasks in the morning, ▶ starts the timer, ⏹ stops it; in the evening I show the plan against what was done and ask how long things took.
4. Look back. In the evening I remind you to sort the Inbox, once a week to do a review (/review). Times, language and timezone are in /settings, contexts in /contexts.

When I ask a question, answer it with "Reply" — otherwise the text goes to your Inbox. /cancel stops sorting.`,

		DestInbox:    "Inbox",
		DestTrash:    "Trash",
		DestNotes:    "Notes",
		DestSomeday:  "Someday/Maybe",
		DestDone:     "Done",
		DestNext:     "Next actions",
		DestWaiting:  "Waiting for",
		DestCalendar: "Calendar",
		DestProject:  "Projects",
	},
}

// T returns the text for key in locale. Completeness of the catalog is enforced by tests.
func T(l Locale, k Key) string {
	return catalog[l][k]
}
