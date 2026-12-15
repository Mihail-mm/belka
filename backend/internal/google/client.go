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
