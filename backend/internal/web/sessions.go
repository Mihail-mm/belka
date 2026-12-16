package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// sessionTTL is how long a sign-in lasts.
const sessionTTL = 30 * 24 * time.Hour

// ErrNoSession means the token is unknown or expired.
var ErrNoSession = errors.New("no such session")

// Session is a signed-in user of the board.
type Session struct {
	User       identity.User
	TelegramID int64
}

// PGSessions keeps sessions in Postgres.
type PGSessions struct{ pool *pgxpool.Pool }

// NewPGSessions returns PGSessions backed by pool.
func NewPGSessions(pool *pgxpool.Pool) *PGSessions { return &PGSessions{pool: pool} }

// Create starts a session and returns its bearer token. The user's expired sessions
// are dropped on the way.
func (s *PGSessions) Create(ctx context.Context, userID uuid.UUID, telegramID int64) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`DELETE FROM web_sessions WHERE user_id = $1 AND expires_at <= now()`, userID,
		); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO web_sessions (token_hash, user_id, telegram_id, expires_at)
			VALUES ($1, $2, $3, now() + make_interval(secs => $4))`,
			tokenHash(token), userID, telegramID, sessionTTL.Seconds())
		return err
	})
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// Session returns the session of token, or ErrNoSession.
func (s *PGSessions) Session(ctx context.Context, token string) (Session, error) {
	var (
		sess   Session
		locale string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.locale, u.timezone, s.telegram_id
		FROM web_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, tokenHash(token),
	).Scan(&sess.User.ID, &locale, &sess.User.Timezone, &sess.TelegramID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, fmt.Errorf("get session: %w", err)
	}
	sess.User.Locale = i18n.Locale(locale)
	return sess, nil
}

// Delete ends the session of token.
func (s *PGSessions) Delete(ctx context.Context, token string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM web_sessions WHERE token_hash = $1`, tokenHash(token)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}
