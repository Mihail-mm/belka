package google

import "testing"

func TestMeetingURL(t *testing.T) {
	video := apiEvent{HangoutLink: "https://meet.google.com/abc-defg-hij"}
	video.ConferenceData.EntryPoints = append(video.ConferenceData.EntryPoints,
		struct {
			EntryPointType string `json:"entryPointType"`
			URI            string `json:"uri"`
		}{"phone", "tel:+1-555"},
		struct {
			EntryPointType string `json:"entryPointType"`
			URI            string `json:"uri"`
		}{"video", "https://us02web.zoom.us/j/123"})
	for name, c := range map[string]struct {
		e    apiEvent
		want string
	}{
		"conference first":             {video, "https://us02web.zoom.us/j/123"},
		"meet":                         {apiEvent{HangoutLink: "https://meet.google.com/abc"}, "https://meet.google.com/abc"},
		"location":                     {apiEvent{Location: "https://zoom.us/j/99?pwd=x"}, "https://zoom.us/j/99?pwd=x"},
		"description href":             {apiEvent{Description: `Join: <a href="https://teams.microsoft.com/l/meetup-join/1">here</a>.`}, "https://teams.microsoft.com/l/meetup-join/1"},
		"text ends a sentence":         {apiEvent{Description: "Call at https://telemost.yandex.ru/j/42."}, "https://telemost.yandex.ru/j/42"},
		"other links":                  {apiEvent{Location: "Office", Description: "Agenda: https://docs.google.com/doc"}, ""},
		"look-alike host":              {apiEvent{Location: "https://notzoom.us/j/1"}, ""},
		"kontur talk description":      {apiEvent{Description: "Пара: https://itmo.ktalk.ru/flow_example."}, "https://itmo.ktalk.ru/flow_example"},
		"kontur talk look-alike host":  {apiEvent{Description: "https://notktalk.ru/flow_example"}, ""},
		"kontur talk deceptive suffix": {apiEvent{Description: "https://itmo.ktalk.ru.example.org/flow_example"}, ""},
		"nothing":                      {apiEvent{}, ""},
	} {
		if got := meetingURL(c.e); got != c.want {
			t.Errorf("%s: meetingURL = %q, want %q", name, got, c.want)
		}
	}
}

func TestPlainText(t *testing.T) {
	got := plainText("<b>Agenda</b><br>1. Budget&nbsp;&amp; plan<br/><br><br><br>Notes: <a href=\"https://x\">doc</a>")
	if want := "Agenda\n1. Budget & plan\n\nNotes: doc"; got != want {
		t.Errorf("plainText = %q, want %q", got, want)
	}
	if got := plainText("  plain\nline  "); got != "plain\nline" {
		t.Errorf("plain text = %q", got)
	}
}
