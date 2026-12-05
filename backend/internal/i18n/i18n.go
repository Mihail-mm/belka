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
	Welcome        Key = "welcome"
	Captured       Key = "captured"
	UnknownCommand Key = "unknown_command"
	OnlyText       Key = "only_text"

	ContextHome     Key = "context_home"
	ContextWork     Key = "context_work"
	ContextCalls    Key = "context_calls"
	ContextInternet Key = "context_internet"
	Context15Min    Key = "context_15min"
)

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

var catalog = map[Locale]map[Key]string{
	RU: {
		Welcome:         "Готово! Пишите сюда всё, что приходит в голову, — я сохраню это во «Входящие». Разберём позже.",
		Captured:        "✓ Во входящих",
		UnknownCommand:  "Такой команды пока нет.",
		OnlyText:        "Пока я понимаю только текст. Голосовые — скоро.",
		ContextHome:     "Дом",
		ContextWork:     "Работа",
		ContextCalls:    "Звонки",
		ContextInternet: "Интернет",
		Context15Min:    "15 минут",
	},
	EN: {
		Welcome:         "All set! Send me anything that comes to mind — I'll keep it in your Inbox. We'll sort it out later.",
		Captured:        "✓ In your inbox",
		UnknownCommand:  "No such command yet.",
		OnlyText:        "For now I only understand text. Voice messages are coming soon.",
		ContextHome:     "Home",
		ContextWork:     "Work",
		ContextCalls:    "Calls",
		ContextInternet: "Internet",
		Context15Min:    "15 minutes",
	},
}

// T returns the text for key in locale. Completeness of the catalog is enforced by tests.
func T(l Locale, k Key) string {
	return catalog[l][k]
}
