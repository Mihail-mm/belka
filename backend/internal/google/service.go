package google

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

// Errors returned by Service.
var (
	// ErrStateNotFound: the sign-in link is unknown, already used or expired.
	ErrStateNotFound = errors.New("sign-in state not found")
	// ErrNotConnected: the user has no connected Google account, or not the one asked about.
	ErrNotConnected = errors.New("google account not connected")
	// ErrAlreadyConnected: another sign-in of the user finished first; this one changed nothing.
	ErrAlreadyConnected = errors.New("google account already connected")
)

// stateTTL is how long a sign-in link from /settings stays valid.
const stateTTL = 10 * time.Minute

// Owner is the user a sign-in link was made for.
type Owner struct {
	UserID     uuid.UUID
	TelegramID int64
	Locale     i18n.Locale
	Timezone   string
}

// Account is a connected Google account. ID changes with every connection, so a
// button made for one connection cannot disconnect the next one.
type Account struct {
	ID          uuid.UUID
	CalendarID  string
	SealedToken []byte
}

// API is Google's OAuth and Calendar API (Client).
type API interface {
	AuthURL(state string) string
	Exchange(ctx context.Context, code string) (refreshToken string, err error)
	CreateCalendar(ctx context.Context, refreshToken, timezone string) (calendarID string, err error)
	DeleteCalendar(ctx context.Context, refreshToken, calendarID string) error
	Revoke(ctx context.Context, refreshToken string) error
}

// Store keeps sign-in states and connected accounts (PGStore).
type Store interface {
	// SaveState saves the user's sign-in state, replacing the user's earlier ones:
	// only the latest link works, so two links cannot create two calendars.
	SaveState(ctx context.Context, state string, userID uuid.UUID, expiresAt time.Time) error
	DeleteState(ctx context.Context, state string) error
	// TakeState deletes the state and returns its owner; ErrStateNotFound if it is unknown or expired.
	TakeState(ctx context.Context, state string, now time.Time) (Owner, error)
	// SaveAccount connects the account; saved is false if the user is already connected.
	SaveAccount(ctx context.Context, userID uuid.UUID, sealedToken []byte, calendarID string) (saved bool, err error)
	// Account returns the user's connected account, or ErrNotConnected.
	Account(ctx context.Context, userID uuid.UUID) (Account, error)
	DeleteAccount(ctx context.Context, userID, accountID uuid.UUID) error
}

// Service connects and disconnects users' Google accounts.
type Service struct {
	api    API
	store  Store
	cipher *Cipher
	now    func() time.Time
}

// NewService returns a Service.
func NewService(api API, store Store, cipher *Cipher) *Service {
	return &Service{api: api, store: store, cipher: cipher, now: time.Now}
}

// ConnectURL returns a single-use Google sign-in link for the user.
func (s *Service) ConnectURL(ctx context.Context, userID uuid.UUID) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	state := base64.RawURLEncoding.EncodeToString(raw)
	if err := s.store.SaveState(ctx, state, userID, s.now().Add(stateTTL)); err != nil {
		return "", err
	}
	return s.api.AuthURL(state), nil
}

// Connect finishes signing in: it takes the state, gets a refresh token for code,
// creates the user's "Belka" calendar and stores the account. It returns the user
// to tell about it.
//
// Two sign-ins of one user can overlap (a new link taken while the first sign-in
// still talks to Google). The first to save wins; the other deletes the calendar
// it created and returns ErrAlreadyConnected. Its token is not revoked: if both
// used the same Google account, Google would revoke the winner's access too.
func (s *Service) Connect(ctx context.Context, state, code string) (Owner, error) {
	owner, err := s.store.TakeState(ctx, state, s.now())
	if err != nil {
		return Owner{}, err
	}
	refreshToken, err := s.api.Exchange(ctx, code)
	if err != nil {
		return Owner{}, err
	}
	sealed, err := s.cipher.Seal(refreshToken)
	if err != nil {
		return Owner{}, err
	}
	calendarID, err := s.api.CreateCalendar(ctx, refreshToken, owner.Timezone)
	if err != nil {
		return Owner{}, err
	}
	saved, err := s.store.SaveAccount(ctx, owner.UserID, sealed, calendarID)
	if err != nil {
		return s.afterFailedSave(ctx, owner, refreshToken, calendarID, err)
	}
	if !saved {
		if err := s.api.DeleteCalendar(ctx, refreshToken, calendarID); err != nil {
			return Owner{}, fmt.Errorf("delete the calendar of an unsaved sign-in: %w", err)
		}
		return Owner{}, ErrAlreadyConnected
	}
	return owner, nil
}

// afterFailedSave finds out whether a failed SaveAccount saved calendarID after all
// (the reply can be lost after the commit). If it did, the user is connected; if it
// surely did not, the calendar is deleted. If the database cannot tell, the calendar
// is kept: deleting a connected calendar would be worse than leaving an extra one.
func (s *Service) afterFailedSave(ctx context.Context, owner Owner, refreshToken, calendarID string, saveErr error) (Owner, error) {
	a, err := s.store.Account(ctx, owner.UserID)
	switch {
	case err == nil && a.CalendarID == calendarID:
		return owner, nil
	case err == nil || errors.Is(err, ErrNotConnected):
		return Owner{}, errors.Join(saveErr, s.api.DeleteCalendar(ctx, refreshToken, calendarID))
	default:
		return Owner{}, errors.Join(saveErr, err)
	}
}

// Cancel forgets the state of a sign-in the user cancelled on Google's consent screen.
func (s *Service) Cancel(ctx context.Context, state string) error {
	return s.store.DeleteState(ctx, state)
}

// Connection returns the ID of the user's connected account; ok is false if there is none.
func (s *Service) Connection(ctx context.Context, userID uuid.UUID) (id uuid.UUID, ok bool, err error) {
	a, err := s.store.Account(ctx, userID)
	if errors.Is(err, ErrNotConnected) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return a.ID, true, nil
}

// Disconnect revokes Belka's access to the user's Google account and forgets it.
// The "Belka" calendar stays in the user's Google account. accountID is the
// connection the user saw: ErrNotConnected if it is gone (already disconnected,
// maybe connected again since).
//
// If the stored token cannot be decrypted (BELKA_TOKEN_KEY was lost or changed),
// Belka cannot revoke it: the account is forgotten anyway so the user can connect
// again, and revokeManually tells them to remove the access in their Google Account.
func (s *Service) Disconnect(ctx context.Context, userID, accountID uuid.UUID) (revokeManually bool, err error) {
	a, err := s.store.Account(ctx, userID)
	if err != nil {
		return false, err
	}
	if a.ID != accountID {
		return false, ErrNotConnected
	}
	refreshToken, err := s.cipher.Open(a.SealedToken)
	if err != nil {
		return true, s.store.DeleteAccount(ctx, userID, a.ID)
	}
	if err := s.api.Revoke(ctx, refreshToken); err != nil {
		return false, fmt.Errorf("disconnect google: %w", err)
	}
	return false, s.store.DeleteAccount(ctx, userID, a.ID)
}
