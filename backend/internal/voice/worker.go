package voice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

const (
	maxAttempts  = 3
	retryStep    = 30 * time.Second // the n-th failure is retried after n steps
	pollInterval = 2 * time.Second
	// maxTranscriptRunes keeps the reply under Telegram's 4096-character message limit.
	maxTranscriptRunes = 3500
)

// Queue holds the voice messages waiting for transcription.
type Queue interface {
	ClaimVoice(ctx context.Context) (gtd.VoiceJob, error)
	CompleteVoice(ctx context.Context, itemID uuid.UUID, transcript string) error
	RetryVoice(ctx context.Context, itemID uuid.UUID, retryAt time.Time) error
	DropVoice(ctx context.Context, itemID uuid.UUID) error
}

// Telegram downloads voice messages and replies to them.
type Telegram interface {
	DownloadFile(ctx context.Context, fileID string) (io.ReadCloser, error)
	Reply(ctx context.Context, chatID int64, messageID int, text string) error
}

// Transcriber turns audio into text.
type Transcriber interface {
	Transcribe(ctx context.Context, audio io.Reader) (string, error)
}

// Worker transcribes captured voice messages in the background, so capture never waits for it.
type Worker struct {
	queue       Queue
	telegram    Telegram
	transcriber Transcriber
	logger      *slog.Logger
	now         func() time.Time
}

// NewWorker returns a worker transcribing the voice messages of q.
func NewWorker(q Queue, tg Telegram, t Transcriber, logger *slog.Logger) *Worker {
	return &Worker{queue: q, telegram: tg, transcriber: t, logger: logger, now: time.Now}
}

// Run transcribes voice messages as they arrive until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		w.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// drain transcribes every voice message that is due.
func (w *Worker) drain(ctx context.Context) {
	for ctx.Err() == nil {
		job, err := w.queue.ClaimVoice(ctx)
		if errors.Is(err, gtd.ErrNoVoiceJob) {
			return
		}
		if err != nil {
			if ctx.Err() == nil {
				w.logger.Error("claim voice message", "err", err)
			}
			return
		}
		if err := w.process(ctx, job); err != nil && ctx.Err() == nil {
			w.logger.Error("voice message", "item_id", job.ItemID, "err", err)
		}
	}
}

func (w *Worker) process(ctx context.Context, job gtd.VoiceJob) error {
	transcript, err := w.transcribe(ctx, job.FileID)
	if ctx.Err() != nil {
		return ctx.Err() // shutting down: the lease runs out and the message is claimed again
	}
	if err != nil {
		return w.fail(ctx, job, err)
	}
	if err := w.queue.CompleteVoice(ctx, job.ItemID, transcript); err != nil {
		return err
	}
	text := fmt.Sprintf(i18n.T(job.Locale, i18n.VoiceTranscribed), truncate(transcript, maxTranscriptRunes))
	return w.telegram.Reply(ctx, job.TelegramID, job.MessageID, text)
}

func (w *Worker) transcribe(ctx context.Context, fileID string) (string, error) {
	audio, err := w.telegram.DownloadFile(ctx, fileID)
	if err != nil {
		return "", err
	}
	defer func() { _ = audio.Close() }()
	return w.transcriber.Transcribe(ctx, audio)
}

// fail retries the voice message later, or after the last attempt drops it and tells the user.
func (w *Worker) fail(ctx context.Context, job gtd.VoiceJob, cause error) error {
	attempt := job.Attempts + 1
	w.logger.Error("transcribe voice message", "item_id", job.ItemID, "attempt", attempt, "err", cause)
	if attempt < maxAttempts {
		return w.queue.RetryVoice(ctx, job.ItemID, w.now().Add(time.Duration(attempt)*retryStep))
	}
	if err := w.queue.DropVoice(ctx, job.ItemID); err != nil {
		return err
	}
	return w.telegram.Reply(ctx, job.TelegramID, job.MessageID, i18n.T(job.Locale, i18n.VoiceFailed))
}

func truncate(text string, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes-1]) + "…"
}
