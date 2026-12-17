package google

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// Scopes Belka asks for: its own calendar (create it, read and write its events) and
// read-only events of the user's other calendars, to show and remind about them.
var scopes = []string{
	"https://www.googleapis.com/auth/calendar.app.created",
	"https://www.googleapis.com/auth/calendar.events.readonly",
}

// ErrScopesMissing is returned when the user unticked a permission on Google's consent screen.
var ErrScopesMissing = errors.New("not all calendar permissions were granted")

// ErrAccessLost means Belka can no longer write to the user's calendar, because the user
// revoked its access in their Google Account or deleted the «Belka» calendar.
var ErrAccessLost = errors.New("google calendar access lost")

// timedEventLength is how long an event with a time lasts in Google: a calendar item
// has only a start.
const timedEventLength = 30 * time.Minute

// Event is a Belka calendar item as a Google event.
type Event struct {
	// ID is the item's google_event_id: for an item made in Belka its UUID without
	// dashes, which fits Google's base32hex alphabet. It is fixed, so pushing an item
	// twice cannot duplicate it.
	ID       string
	Summary  string
	Start    time.Time
	AllDay   bool           // Start's date in Location is the day
	Location *time.Location // the user's timezone
}

// RemoteEvent is an event read from Google. An all-day event starts at the local
// midnight of its day in the user's timezone, as Belka keeps all-day items.
type RemoteEvent struct {
	ID      string
	Summary string
	Start   time.Time
	AllDay  bool
	// What else the event says; empty if it does not.
	MeetingURL  string // the video call (see meetingURL)
	Location    string
	Description string // plain text
}

// Client talks to Google's OAuth and Calendar APIs.
type Client struct {
	oauth     *oauth2.Config
	http      *http.Client
	apiBase   string
	revokeURL string
}

// NewClient returns a client of the OAuth app clientID; Google redirects back to redirectURL.
func NewClient(clientID, clientSecret, redirectURL string) *Client {
	return &Client{
		oauth: &oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			Scopes:       scopes,
			Endpoint: oauth2.Endpoint{
				AuthURL:   "https://accounts.google.com/o/oauth2/v2/auth",
				TokenURL:  "https://oauth2.googleapis.com/token",
				AuthStyle: oauth2.AuthStyleInParams,
			},
		},
		http:      &http.Client{Timeout: 30 * time.Second},
		apiBase:   "https://www.googleapis.com/calendar/v3",
		revokeURL: "https://oauth2.googleapis.com/revoke",
	}
}

// AuthURL is Google's sign-in page for state. Consent is always asked, so Google
// returns a refresh token even to a user who connected before.
func (c *Client) AuthURL(state string) string {
	return c.oauth.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce)
}

// Exchange trades the code from the callback for a refresh token.
func (c *Client) Exchange(ctx context.Context, code string) (string, error) {
	tok, err := c.oauth.Exchange(c.withHTTP(ctx), code)
	if err != nil {
		return "", fmt.Errorf("exchange code: %w", err)
	}
	if tok.RefreshToken == "" {
		return "", errors.New("google returned no refresh token")
	}
	granted, _ := tok.Extra("scope").(string)
	for _, s := range scopes {
		if !strings.Contains(" "+granted+" ", " "+s+" ") {
			return "", ErrScopesMissing
		}
	}
	return tok.RefreshToken, nil
}

// CreateCalendar creates the "Belka" calendar in timezone and returns its ID.
func (c *Client) CreateCalendar(ctx context.Context, refreshToken, timezone string) (string, error) {
	body, err := json.Marshal(map[string]string{"summary": "Belka", "timeZone": timezone})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiBase+"/calendars", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.authorized(ctx, refreshToken).Do(req)
	if err != nil {
		return "", fmt.Errorf("create calendar: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("create calendar: %s: %s", resp.Status, readSnippet(resp.Body))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return "", fmt.Errorf("decode created calendar: %w", err)
	}
	if created.ID == "" {
		return "", errors.New("created calendar has no id")
	}
	return created.ID, nil
}

// DeleteCalendar deletes a calendar Belka created.
func (c *Client) DeleteCalendar(ctx context.Context, refreshToken, calendarID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.apiBase+"/calendars/"+url.PathEscape(calendarID), nil)
	if err != nil {
		return err
	}
	resp, err := c.authorized(ctx, refreshToken).Do(req)
	if err != nil {
		return fmt.Errorf("delete calendar: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("delete calendar: %s: %s", resp.Status, readSnippet(resp.Body))
	}
	return nil
}

// PutEvent writes the event to the calendar: it replaces the event with e.ID, or
// creates it. Returns ErrAccessLost if the token was revoked or the calendar is gone.
func (c *Client) PutEvent(ctx context.Context, refreshToken, calendarID string, e Event) error {
	body, err := json.Marshal(eventBody(e))
	if err != nil {
		return err
	}
	status, err := c.send(ctx, refreshToken, http.MethodPut, c.eventURL(calendarID, e.ID), body)
	if err != nil || status != http.StatusNotFound {
		return err
	}
	status, err = c.send(ctx, refreshToken, http.MethodPost, c.eventsURL(calendarID), body)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return fmt.Errorf("calendar %s: %w", calendarID, ErrAccessLost)
	}
	return nil
}

// RenameEvent changes only the event's title, keeping whatever else the user set in
// Google; found is false if there is no such event.
func (c *Client) RenameEvent(ctx context.Context, refreshToken, calendarID, eventID, summary string) (bool, error) {
	body, err := json.Marshal(map[string]string{"summary": summary})
	if err != nil {
		return false, err
	}
	status, err := c.send(ctx, refreshToken, http.MethodPatch, c.eventURL(calendarID, eventID), body)
	if err != nil {
		return false, err
	}
	return status != http.StatusNotFound, nil
}

// DeleteEvent deletes an event; one already deleted (410) or missing (404) counts as deleted.
func (c *Client) DeleteEvent(ctx context.Context, refreshToken, calendarID, eventID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.eventURL(calendarID, eventID), nil)
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, refreshToken, req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 == 2 || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return nil
	}
	return fmt.Errorf("DELETE %s: %s: %s", req.URL.Path, resp.Status, readSnippet(resp.Body))
}

// ListEvents returns the events of a calendar ("primary" is the user's main one) that
// overlap from–to, a recurring event as its single instances. Cancelled events,
// declined invitations and special events (birthdays, out of office, …) are left out.
// Returns ErrAccessLost if the token was revoked or the calendar is gone.
func (c *Client) ListEvents(ctx context.Context, refreshToken, calendarID string, from, to time.Time, loc *time.Location) ([]RemoteEvent, error) {
	query := url.Values{
		"singleEvents": {"true"},
		"eventTypes":   {"default"},
		"timeMin":      {from.Format(time.RFC3339)},
		"timeMax":      {to.Format(time.RFC3339)},
		"maxResults":   {"2500"},
	}
	var events []RemoteEvent
	for {
		var page struct {
			Items         []apiEvent `json:"items"`
			NextPageToken string     `json:"nextPageToken"`
		}
		found, err := c.get(ctx, refreshToken, c.eventsURL(calendarID)+"?"+query.Encode(), &page)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("calendar %s: %w", calendarID, ErrAccessLost)
		}
		for _, e := range page.Items {
			re, ok, err := e.remote(loc)
			if err != nil {
				return nil, err
			}
			if ok {
				events = append(events, re)
			}
		}
		if page.NextPageToken == "" {
			return events, nil
		}
		query.Set("pageToken", page.NextPageToken)
	}
}

// GetEvent returns one event; found is false if it was deleted or the user declined it.
func (c *Client) GetEvent(ctx context.Context, refreshToken, calendarID, eventID string, loc *time.Location) (RemoteEvent, bool, error) {
	var e apiEvent
	found, err := c.get(ctx, refreshToken, c.eventURL(calendarID, eventID), &e)
	if err != nil || !found {
		return RemoteEvent{}, false, err
	}
	return e.remote(loc)
}

// apiEvent is the part of Google's event resource Belka reads.
type apiEvent struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
	Start   struct {
		Date     string `json:"date"`
		DateTime string `json:"dateTime"`
	} `json:"start"`
	Attendees []struct {
		Self           bool   `json:"self"`
		ResponseStatus string `json:"responseStatus"`
	} `json:"attendees"`
	Location       string `json:"location"`
	Description    string `json:"description"` // may be HTML
	HangoutLink    string `json:"hangoutLink"`
	ConferenceData struct {
		EntryPoints []struct {
			EntryPointType string `json:"entryPointType"`
			URI            string `json:"uri"`
		} `json:"entryPoints"`
	} `json:"conferenceData"`
}

// remote converts e; ok is false for an event Belka does not show.
func (e apiEvent) remote(loc *time.Location) (RemoteEvent, bool, error) {
	if e.Status == "cancelled" {
		return RemoteEvent{}, false, nil
	}
	for _, a := range e.Attendees {
		if a.Self && a.ResponseStatus == "declined" {
			return RemoteEvent{}, false, nil
		}
	}
	re := RemoteEvent{
		ID: e.ID, Summary: e.Summary,
		MeetingURL: meetingURL(e), Location: strings.TrimSpace(e.Location), Description: plainText(e.Description),
	}
	var err error
	if e.Start.Date != "" {
		re.AllDay = true
		re.Start, err = time.ParseInLocation(time.DateOnly, e.Start.Date, loc)
	} else {
		re.Start, err = time.Parse(time.RFC3339, e.Start.DateTime)
	}
	if err != nil {
		return RemoteEvent{}, false, fmt.Errorf("event %s start: %w", e.ID, err)
	}
	return re, true, nil
}

func (c *Client) eventsURL(calendarID string) string {
	return c.apiBase + "/calendars/" + url.PathEscape(calendarID) + "/events"
}

func (c *Client) eventURL(calendarID, eventID string) string {
	return c.eventsURL(calendarID) + "/" + url.PathEscape(eventID)
}

// send makes an authorized JSON request and returns 2xx or 404 as a status; anything
// else is an error. A refresh token Google refuses gives ErrAccessLost.
func (c *Client) send(ctx context.Context, refreshToken, method, url string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.do(ctx, refreshToken, req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 == 2 || resp.StatusCode == http.StatusNotFound {
		return resp.StatusCode, nil
	}
	return 0, fmt.Errorf("%s %s: %s: %s", method, req.URL.Path, resp.Status, readSnippet(resp.Body))
}

// get reads JSON into v; found is false on 404 or 410 (a deleted event).
func (c *Client) get(ctx context.Context, refreshToken, url string, v any) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	resp, err := c.do(ctx, refreshToken, req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("GET %s: %s: %s", req.URL.Path, resp.Status, readSnippet(resp.Body))
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return false, fmt.Errorf("GET %s: decode: %w", req.URL.Path, err)
	}
	return true, nil
}

// do sends an authorized request. A refresh token Google refuses gives ErrAccessLost.
func (c *Client) do(ctx context.Context, refreshToken string, req *http.Request) (*http.Response, error) {
	resp, err := c.authorized(ctx, refreshToken).Do(req)
	var refused *oauth2.RetrieveError
	if errors.As(err, &refused) && refused.ErrorCode == "invalid_grant" {
		return nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, ErrAccessLost)
	}
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, err)
	}
	return resp, nil
}

type eventTime struct {
	Date     string `json:"date,omitempty"`
	DateTime string `json:"dateTime,omitempty"`
	TimeZone string `json:"timeZone,omitempty"`
}

// eventBody is the JSON of e. Google's own reminders are off: Belka reminds about the item.
func eventBody(e Event) map[string]any {
	var start, end eventTime
	if e.AllDay {
		day := e.Start.In(e.Location)
		start = eventTime{Date: day.Format(time.DateOnly)}
		end = eventTime{Date: day.AddDate(0, 0, 1).Format(time.DateOnly)}
	} else {
		start = eventTime{DateTime: e.Start.Format(time.RFC3339), TimeZone: e.Location.String()}
		end = eventTime{DateTime: e.Start.Add(timedEventLength).Format(time.RFC3339), TimeZone: e.Location.String()}
	}
	return map[string]any{
		"id":        e.ID,
		"status":    "confirmed", // brings back an event deleted when its item left the calendar
		"summary":   e.Summary,
		"start":     start,
		"end":       end,
		"reminders": map[string]any{"useDefault": false},
	}
}

// Revoke revokes the refresh token and the access granted with it. A token that is
// already invalid (the user revoked access in their Google account) counts as revoked.
func (c *Client) Revoke(ctx context.Context, refreshToken string) error {
	form := url.Values{"token": {refreshToken}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.revokeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body := readSnippet(resp.Body)
	if resp.StatusCode == http.StatusOK || strings.Contains(body, "invalid_token") {
		return nil
	}
	return fmt.Errorf("revoke token: %s: %s", resp.Status, body)
}

// authorized returns an HTTP client that sends an access token obtained with refreshToken.
func (c *Client) authorized(ctx context.Context, refreshToken string) *http.Client {
	ctx = c.withHTTP(ctx)
	return oauth2.NewClient(ctx, c.oauth.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken}))
}

// withHTTP makes the oauth2 package use the client's HTTP client with its timeout.
func (c *Client) withHTTP(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, c.http)
}

// readSnippet reads the start of an error response for the log.
func readSnippet(r io.Reader) string {
	b, _ := io.ReadAll(io.LimitReader(r, 512))
	return string(b)
}
