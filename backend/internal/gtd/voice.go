package gtd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

// ErrNoVoiceJob means no voice message is waiting to be transcribed.
var ErrNoVoiceJob = errors.New("no voice message to transcribe")

// voiceLease is how long a claimed voice message stays with its worker; after that
// (the process died mid-transcription) it is claimed again.
const voiceLease = 5 * time.Minute

// VoiceJob is a voice message to transcribe and where to report the result.
type VoiceJob struct {
	ItemID     uuid.UUID
	FileID     string // Telegram file_id of the audio
	Attempts   int    // failed attempts so far
	TelegramID int64  // the user's private chat
	MessageID  int    // the user's voice message, to reply to
	Locale     i18n.Locale
}

// CaptureVoice puts a voice message into the user's Inbox, to be transcribed in the background.
// Until then the item has no content and is not offered for clarifying.
func (s *Service) CaptureVoice(ctx context.Context, userID uuid.UUID, fileID string, messageID int) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO items (id, user_id, list, source, voice_file_id, voice_message_id, transcription)
		VALUES ($1, $2, 'inbox', 'voice', $3, $4, 'pending')`,
		id, userID, fileID, messageID,
	); err != nil {
		return uuid.Nil, fmt.Errorf("insert voice item: %w", err)
	}
	return id, nil
}

// ClaimVoice takes the oldest voice message due for transcription, or returns ErrNoVoiceJob.
func (s *Service) ClaimVoice(ctx context.Context) (VoiceJob, error) {
	var (
		job        VoiceJob
		telegramID string
		locale     string
	)
	err := s.pool.QueryRow(ctx, `
		UPDATE items i SET transcription_started_at = now()
		FROM users u, user_identities ui
		WHERE i.id = (
			SELECT id FROM items
			WHERE transcription = 'pending' AND transcription_retry_at <= now()
			  AND (transcription_started_at IS NULL OR transcription_started_at < now() - make_interval(secs => $1))
			ORDER BY created_at, id
			LIMIT 1
			FOR UPDATE SKIP LOCKED)
		  AND u.id = i.user_id AND ui.user_id = i.user_id AND ui.provider = 'telegram'
		RETURNING i.id, i.voice_file_id, i.transcription_attempts, ui.external_id, i.voice_message_id, u.locale`,
		voiceLease.Seconds(),
	).Scan(&job.ItemID, &job.FileID, &job.Attempts, &telegramID, &job.MessageID, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return VoiceJob{}, ErrNoVoiceJob
	}
	if err != nil {
		return VoiceJob{}, fmt.Errorf("claim voice message: %w", err)
	}
	if job.TelegramID, err = strconv.ParseInt(telegramID, 10, 64); err != nil {
		return VoiceJob{}, fmt.Errorf("telegram id %q: %w", telegramID, err)
	}
	job.Locale = i18n.Locale(locale)
	return job, nil
}

// CompleteVoice stores the transcript as the item's content; the item is now an ordinary Inbox item.
func (s *Service) CompleteVoice(ctx context.Context, itemID uuid.UUID, transcript string) error {
	transcript = strings.TrimSpace(transcript)
	if transcript == "" {
		return ErrEmptyContent
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE items SET content = $2, transcription = 'done', transcription_started_at = NULL, updated_at = now()
		WHERE id = $1 AND transcription = 'pending'`, itemID, transcript); err != nil {
		return fmt.Errorf("save transcript: %w", err)
	}
	return nil
}

// RetryVoice counts a failed attempt and makes the voice message due again at retryAt.
func (s *Service) RetryVoice(ctx context.Context, itemID uuid.UUID, retryAt time.Time) error {
	if _, err := s.pool.Exec(ctx, `
		UPDATE items SET transcription_attempts = transcription_attempts + 1,
		       transcription_retry_at = $2, transcription_started_at = NULL, updated_at = now()
		WHERE id = $1 AND transcription = 'pending'`, itemID, retryAt); err != nil {
		return fmt.Errorf("retry voice transcription: %w", err)
	}
	return nil
}

// DropVoice deletes a voice message that could not be transcribed: without content
// it is no use in the Inbox, and the user is asked to send it again.
func (s *Service) DropVoice(ctx context.Context, itemID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM items WHERE id = $1 AND transcription = 'pending'`, itemID); err != nil {
		return fmt.Errorf("drop voice message: %w", err)
	}
	return nil
}
