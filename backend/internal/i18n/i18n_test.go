package i18n

import "testing"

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

func TestParseLocale(t *testing.T) {
	if l, err := ParseLocale("ru"); err != nil || l != RU {
		t.Fatalf("ParseLocale(ru) = %q, %v", l, err)
	}
	if _, err := ParseLocale("de"); err == nil {
		t.Fatal("ParseLocale(de): expected an error")
	}
}
