package gtd

import (
	"errors"
	"slices"
	"testing"
)

func TestHashtags(t *testing.T) {
	for text, want := range map[string][]string{
		"купить билеты #Поездка #работа": {"поездка", "работа"},
		"#to-do first":                 {"to-do"},
		"line\n#next_week":             {"next_week"},
		"https://example.com/page#top": nil,
		"issue #42":                    nil,
		"no tags":                      nil,
	} {
		if got := hashtags(text); !slices.Equal(got, want) {
			t.Errorf("hashtags(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestNormalizeTags(t *testing.T) {
	got, err := normalizeTags([]string{" #Work", "trip", "work", "Trip"})
	if err != nil || !slices.Equal(got, []string{"trip", "work"}) {
		t.Fatalf("normalizeTags = %q, %v", got, err)
	}
	for _, bad := range []string{"", "#", "two words", "a,b"} {
		if _, err := normalizeTags([]string{bad}); !errors.Is(err, ErrBadTag) {
			t.Errorf("normalizeTags(%q): err = %v, want ErrBadTag", bad, err)
		}
	}
}
