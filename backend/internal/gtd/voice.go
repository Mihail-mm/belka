package gtd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrNoVoiceJob indicates that no voice transcription job is ready to claim.
var ErrNoVoiceJob = errors.New("no voice transcription job")

// VoiceJob is a claimed transcription job. Attempts includes this attempt.
type VoiceJob struct {
	ItemID    uuid.UUID
	UserID    uuid.UUID
	ObjectKey string
	Attempts  int
	ChatID    int64
	MessageID int
}

// VoiceDelivery is the Telegram acknowledgement to update after transcription.
type VoiceDelivery struct {
	ChatID    int64
	MessageID int
	Status    string
	Content   string
	Locale    string
}

// CaptureVoice creates a pending Inbox item referencing a temporary R2 object.
func (s *Service) CaptureVoice(ctx context.Context, userID uuid.UUID, objectKey string) (uuid.UUID, error) {
	objectKey = strings.TrimSpace(objectKey)
	if objectKey == "" {
		return uuid.Nil, errors.New("voice object key is empty")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO items (id, user_id, list, content, source, voice_object_key, transcription)
		VALUES ($1, $2, 'inbox', '🎤', 'voice', $3, 'pending')`, id, userID, objectKey); err != nil {
		return uuid.Nil, fmt.Errorf("insert voice item: %w", err)
	}
	return id, nil
}

// ClaimVoice returns and locks one due pending job, or ErrNoVoiceJob.
func (s *Service) ClaimVoice(ctx context.Context) (VoiceJob, error) {
	var job VoiceJob
	err := s.pool.QueryRow(ctx, `
		WITH candidate AS (
			SELECT id FROM items
			WHERE source = 'voice' AND transcription = 'pending'
			  AND transcription_retry_at <= now()
			ORDER BY created_at, id
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE items AS i
		SET transcription = 'processing',
		    transcription_attempts = transcription_attempts + 1,
		    transcription_started_at = now(), updated_at = now()
		FROM candidate
		WHERE i.id = candidate.id
		RETURNING i.id, i.user_id, i.voice_object_key, i.transcription_attempts,
		          COALESCE(i.voice_chat_id, 0), COALESCE(i.voice_message_id, 0)`,
	).Scan(&job.ItemID, &job.UserID, &job.ObjectKey, &job.Attempts, &job.ChatID, &job.MessageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return VoiceJob{}, ErrNoVoiceJob
	}
	if err != nil {
		return VoiceJob{}, fmt.Errorf("claim voice job: %w", err)
	}
	return job, nil
}

// RequeueStaleVoice releases jobs left in processing after a process crash.
func (s *Service) RequeueStaleVoice(ctx context.Context, staleAfter time.Duration) error {
	if staleAfter <= 0 {
		return errors.New("stale voice timeout must be positive")
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE items SET transcription = 'pending', transcription_started_at = NULL, updated_at = now()
		WHERE source = 'voice' AND transcription = 'processing'
		  AND transcription_started_at < now() - ($1 * interval '1 second')`, staleAfter.Seconds())
	if err != nil {
		return fmt.Errorf("requeue stale voice jobs: %w", err)
	}
	return nil
}

// CompleteVoice stores the transcript while retaining the object key until deletion succeeds.
func (s *Service) CompleteVoice(ctx context.Context, itemID uuid.UUID, transcript string) (VoiceDelivery, error) {
	transcript = strings.TrimSpace(transcript)
	if transcript == "" {
		return VoiceDelivery{}, errors.New("transcript is empty")
	}
	var delivery VoiceDelivery
	err := s.pool.QueryRow(ctx, `
		UPDATE items SET content = $2, transcription = 'done', transcription_started_at = NULL,
		                 updated_at = now()
		WHERE id = $1 AND source = 'voice' AND transcription = 'processing'
		RETURNING COALESCE(voice_chat_id, 0), COALESCE(voice_message_id, 0), transcription, content`,
		itemID, transcript).Scan(&delivery.ChatID, &delivery.MessageID, &delivery.Status, &delivery.Content)
	if errors.Is(err, pgx.ErrNoRows) {
		return VoiceDelivery{}, ErrNotFound
	}
	if err != nil {
		return VoiceDelivery{}, fmt.Errorf("save voice transcript: %w", err)
	}
	return delivery, nil
}

// FailVoice schedules a retry or marks the item failed when attempts are exhausted.
func (s *Service) FailVoice(ctx context.Context, itemID uuid.UUID, retryAt time.Time, final bool) (VoiceDelivery, error) {
	status := "pending"
	if final {
		status = "failed"
	}
	var delivery VoiceDelivery
	err := s.pool.QueryRow(ctx, `
		UPDATE items SET transcription = $2, transcription_retry_at = $3,
		                 content = CASE WHEN $4 THEN '🎤' ELSE content END,
		                 transcription_started_at = NULL, updated_at = now()
		WHERE id = $1 AND source = 'voice' AND transcription = 'processing'
		RETURNING COALESCE(voice_chat_id, 0), COALESCE(voice_message_id, 0), transcription, content`,
		itemID, status, retryAt, final).Scan(&delivery.ChatID, &delivery.MessageID, &delivery.Status, &delivery.Content)
	if errors.Is(err, pgx.ErrNoRows) {
		return VoiceDelivery{}, ErrNotFound
	}
	if err != nil {
		return VoiceDelivery{}, fmt.Errorf("update failed voice transcription: %w", err)
	}
	return delivery, nil
}

// VoiceDeliveries lists finished voice items whose Telegram acknowledgement needs updating.
func (s *Service) VoiceDeliveries(ctx context.Context, limit int) ([]VoiceDelivery, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT i.voice_chat_id, i.voice_message_id, i.transcription, i.content, u.locale
		FROM items i JOIN users u ON u.id = i.user_id
		WHERE i.source = 'voice' AND i.transcription IN ('done', 'failed')
		  AND i.voice_chat_id IS NOT NULL AND i.voice_message_id IS NOT NULL AND i.voice_notified_at IS NULL
		ORDER BY i.updated_at, i.id LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list voice deliveries: %w", err)
	}
	deliveries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (VoiceDelivery, error) {
		var d VoiceDelivery
		err := row.Scan(&d.ChatID, &d.MessageID, &d.Status, &d.Content, &d.Locale)
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("collect voice deliveries: %w", err)
	}
	return deliveries, nil
}

// MarkVoiceNotified records that the bot acknowledgement has been updated successfully.
func (s *Service) MarkVoiceNotified(ctx context.Context, chatID int64, messageID int) error {
	if _, err := s.pool.Exec(ctx, `
		UPDATE items SET voice_notified_at = now(), updated_at = now()
		WHERE voice_chat_id = $1 AND voice_message_id = $2 AND source = 'voice'`, chatID, messageID); err != nil {
		return fmt.Errorf("mark voice acknowledgement notified: %w", err)
	}
	return nil
}

// VoiceAcknowledged stores the bot's acknowledgement ID and returns current job state.
func (s *Service) VoiceAcknowledged(ctx context.Context, userID, itemID uuid.UUID, chatID int64, messageID int) (VoiceDelivery, error) {
	var delivery VoiceDelivery
	err := s.pool.QueryRow(ctx, `
		UPDATE items SET voice_chat_id = $3, voice_message_id = $4, updated_at = now()
		WHERE id = $1 AND user_id = $2 AND source = 'voice'
		RETURNING COALESCE(voice_chat_id, 0), COALESCE(voice_message_id, 0), transcription, content`,
		itemID, userID, chatID, messageID).Scan(&delivery.ChatID, &delivery.MessageID, &delivery.Status, &delivery.Content)
	if errors.Is(err, pgx.ErrNoRows) {
		return VoiceDelivery{}, ErrNotFound
	}
	if err != nil {
		return VoiceDelivery{}, fmt.Errorf("save voice acknowledgement: %w", err)
	}
	return delivery, nil
}

// VoiceCleanupKeys lists completed or failed voice objects whose deletion is still pending.
func (s *Service) VoiceCleanupKeys(ctx context.Context, limit int) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT voice_object_key FROM items
		WHERE source = 'voice' AND transcription IN ('done', 'failed') AND voice_object_key IS NOT NULL
		ORDER BY updated_at, id LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list voice cleanup objects: %w", err)
	}
	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
		var key string
		err := row.Scan(&key)
		return key, err
	})
	if err != nil {
		return nil, fmt.Errorf("collect voice cleanup objects: %w", err)
	}
	return keys, nil
}

// VoiceObjectDeleted clears a successfully deleted (or already missing) temporary key.
func (s *Service) VoiceObjectDeleted(ctx context.Context, objectKey string) error {
	if _, err := s.pool.Exec(ctx, `UPDATE items SET voice_object_key = NULL, updated_at = now() WHERE voice_object_key = $1`, objectKey); err != nil {
		return fmt.Errorf("clear deleted voice object key: %w", err)
	}
	return nil
}

// DeleteVoiceItem removes a pending Inbox item if its R2 upload could not be committed.
func (s *Service) DeleteVoiceItem(ctx context.Context, itemID, userID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM items WHERE id = $1 AND user_id = $2 AND source = 'voice'`, itemID, userID); err != nil {
		return fmt.Errorf("delete uncommitted voice item: %w", err)
	}
	return nil
}
