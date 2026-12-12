package i18n

import (
	"testing"
	"unicode/utf8"
)

// Every locale must define exactly the same keys, each with a non-empty text.
func TestCatalogIsComplete(t *testing.T) {
	reference := catalog[EN]
	for _, l := range Locales {
		texts, ok := catalog[l]
		if !ok {
			t.Fatalf("locale %q has no catalog", l)
		}
		if len(texts) != len(reference) {
			t.Errorf("locale %q has %d keys, want %d", l, len(texts), len(reference))
		}
		for k := range reference {
			if texts[k] == "" {
				t.Errorf("locale %q: missing text for %q", l, k)
			}
		}
		if LanguageNames[l] == "" {
			t.Errorf("locale %q has no language name", l)
		}
		for d := range 7 {
			if Weekdays[l][d] == "" || WeekdaysShort[l][d] == "" {
				t.Errorf("locale %q has no name for weekday %d", l, d)
			}
		}
	}
}

// Telegram rejects longer bot descriptions, and the bot would then fail to start.
func TestBotDescriptionsFitTelegramLimits(t *testing.T) {
	for _, l := range Locales {
		if n := utf8.RuneCountInString(T(l, BotDescription)); n > 512 {
			t.Errorf("locale %q: description has %d characters, Telegram allows 512", l, n)
		}
		if n := utf8.RuneCountInString(T(l, BotShortDescription)); n > 120 {
			t.Errorf("locale %q: short description has %d characters, Telegram allows 120", l, n)
		}
	}
}

func TestParseLocale(t *testing.T) {
	if l, err := ParseLocale("ru"); err != nil || l != RU {
		t.Fatalf("ParseLocale(ru) = %q, %v", l, err)
	}
	if _, err := ParseLocale("de"); err == nil {
		t.Fatal("ParseLocale(de): expected an error")
	}
}
