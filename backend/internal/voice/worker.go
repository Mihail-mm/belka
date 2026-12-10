package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

const (
	maxAttempts     = 3
	pollInterval    = 3 * time.Second
	staleJobWindow  = 5 * time.Minute
	requeueInterval = time.Minute
)

type queue interface {
	ClaimVoice(context.Context) (gtd.VoiceJob, error)
	RequeueStaleVoice(context.Context, time.Duration) error
	CompleteVoice(context.Context, uuid.UUID, string) (gtd.VoiceDelivery, error)
	FailVoice(context.Context, uuid.UUID, time.Time, bool) (gtd.VoiceDelivery, error)
	VoiceCleanupKeys(context.Context, int) ([]string, error)
	VoiceObjectDeleted(context.Context, string) error
	VoiceDeliveries(context.Context, int) ([]gtd.VoiceDelivery, error)
	MarkVoiceNotified(context.Context, int64, int) error
}

type notifier interface {
	EditVoiceAcknowledgement(context.Context, int64, int, string) error
}

// Worker processes pending voice items and performs retryable R2 cleanup.
type Worker struct {
	queue       queue
	objects     ObjectStore
	transcriber transcriber
	notifier    notifier
	logger      *slog.Logger
	clock       func() time.Time
}

// NewWorker constructs the asynchronous speech-to-text worker.
func NewWorker(q queue, objects ObjectStore, apiKey string, notify notifier, logger *slog.Logger) *Worker {
	return &Worker{queue: q, objects: objects, transcriber: newOpenAITranscriber(apiKey), notifier: notify, logger: logger, clock: time.Now}
}

// Run polls for pending work until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	if err := w.queue.RequeueStaleVoice(ctx, staleJobWindow); err != nil && ctx.Err() == nil {
		w.logger.Error("requeue stale voice jobs", "err", err)
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	requeueTicker := time.NewTicker(requeueInterval)
	defer requeueTicker.Stop()
	for {
		w.processAvailable(ctx)
		w.cleanupObjects(ctx)
		w.deliverCompleted(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-requeueTicker.C:
			if err := w.queue.RequeueStaleVoice(ctx, staleJobWindow); err != nil && ctx.Err() == nil {
				w.logger.Error("requeue stale voice jobs", "err", err)
			}
		}
	}
}

func (w *Worker) processAvailable(ctx context.Context) {
	for ctx.Err() == nil {
		job, err := w.queue.ClaimVoice(ctx)
		if errors.Is(err, gtd.ErrNoVoiceJob) {
			return
		}
		if err != nil {
			if ctx.Err() == nil {
				w.logger.Error("claim voice transcription", "err", err)
			}
			return
		}
		w.process(ctx, job)
	}
}

func (w *Worker) process(ctx context.Context, job gtd.VoiceJob) {
	audio, err := w.objects.Get(ctx, job.ObjectKey)
	if err == nil {
		var transcript string
		transcript, err = w.transcriber.Transcribe(ctx, audio)
		if closeErr := audio.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			if _, saveErr := w.queue.CompleteVoice(ctx, job.ItemID, transcript); saveErr != nil {
				w.logger.Error("save voice transcript", "item_id", job.ItemID, "err", saveErr)
			}
			return
		}
	}
	final := job.Attempts >= maxAttempts
	retryAt := w.clock().Add(time.Duration(job.Attempts*15) * time.Second)
	if final {
		retryAt = w.clock()
	}
	if _, updateErr := w.queue.FailVoice(ctx, job.ItemID, retryAt, final); updateErr != nil {
		w.logger.Error("update voice transcription failure", "item_id", job.ItemID, "err", updateErr)
		return
	}
	w.logger.Error("transcribe voice message", "item_id", job.ItemID, "attempt", job.Attempts, "final", final, "err", err)
}

func (w *Worker) deliverCompleted(ctx context.Context) {
	deliveries, err := w.queue.VoiceDeliveries(ctx, 50)
	if err != nil {
		w.logger.Error("list voice acknowledgements", "err", err)
		return
	}
	for _, d := range deliveries {
		text := i18n.T(i18n.Locale(d.Locale), i18n.VoiceFailed)
		if d.Status == "done" {
			text = i18n.T(i18n.Locale(d.Locale), i18n.VoiceTranscribed)
			text = fmt.Sprintf(text, truncateTranscript(d.Content, 3500))
		}
		if err := w.notifier.EditVoiceAcknowledgement(ctx, d.ChatID, d.MessageID, text); err != nil {
			if ctx.Err() == nil {
				w.logger.Error("edit voice acknowledgement", "message_id", d.MessageID, "err", err)
			}
			continue
		}
		if err := w.queue.MarkVoiceNotified(ctx, d.ChatID, d.MessageID); err != nil {
			w.logger.Error("mark voice acknowledgement", "message_id", d.MessageID, "err", err)
		}
	}
}

func (w *Worker) cleanupObjects(ctx context.Context) {
	keys, err := w.queue.VoiceCleanupKeys(ctx, 100)
	if err != nil {
		w.logger.Error("list voice objects to clean up", "err", err)
		return
	}
	for _, key := range keys {
		if err := w.objects.Delete(ctx, key); err != nil {
			if ctx.Err() == nil {
				w.logger.Error("delete temporary voice object", "err", err)
			}
			continue
		}
		if err := w.queue.VoiceObjectDeleted(ctx, key); err != nil {
			w.logger.Error("clear temporary voice object key", "err", err)
		}
	}
}

func truncateTranscript(text string, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes-1]) + "…"
}
