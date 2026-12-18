package google

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

// meetingHosts are the video call services whose links in an event's location or
// description count as its meeting link.
var meetingHosts = []string{
	"zoom.us", "zoom.com", "meet.google.com", "teams.microsoft.com", "teams.live.com",
	"webex.com", "whereby.com", "telemost.yandex.ru", "meet.jit.si", "ktalk.ru",
}

var (
	urlPattern   = regexp.MustCompile(`https?://[^\s<>"']+`)
	breakPattern = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</div>|</li>`)
	tagPattern   = regexp.MustCompile(`<[^>]*>`)
	blankLines   = regexp.MustCompile(`\n{3,}`)
)

// meetingURL is the event's video call: its conference (Meet, or Zoom and Teams added
// through their Google add-ons), else the first call link in its location or description.
func meetingURL(e apiEvent) string {
	for _, ep := range e.ConferenceData.EntryPoints {
		if ep.EntryPointType == "video" && ep.URI != "" {
			return ep.URI
		}
	}
	if e.HangoutLink != "" {
		return e.HangoutLink
	}
	// The raw description: a link written as <a href> keeps its address there.
	for _, text := range []string{e.Location, e.Description} {
		for _, link := range urlPattern.FindAllString(html.UnescapeString(text), -1) {
			link = strings.TrimRight(link, ".,;:)")
			if isMeeting(link) {
				return link
			}
		}
	}
	return ""
}

func isMeeting(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range meetingHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// plainText turns an event description, which Google keeps as HTML when it was written
// in its editor, into text with line breaks.
func plainText(s string) string {
	s = breakPattern.ReplaceAllString(s, "\n")
	s = html.UnescapeString(tagPattern.ReplaceAllString(s, ""))
	s = strings.ReplaceAll(s, " ", " ")
	return strings.TrimSpace(blankLines.ReplaceAllString(s, "\n\n"))
}
