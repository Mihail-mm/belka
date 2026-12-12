//go:build integration

package gtd

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func TestVoiceTranscription(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	telegramID := rand.Int64N(1 << 40)
	u, err := identity.NewService(pool, &wakes{}).RegisterTelegram(ctx, telegramID, i18n.RU)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	s := NewService(pool, &wakes{})

	voiceID, err := s.CaptureVoice(ctx, u.ID, "file-1", 42)
	if err != nil {
		t.Fatal(err)
	}
	textID, err := s.CaptureText(ctx, u.ID, "later")
	if err != nil {
		t.Fatal(err)
	}
	// Not offered for clarifying until it has content, although it is older.
	if it, err := s.OldestInbox(ctx, u.ID); err != nil || it.ID != textID {
		t.Fatalf("oldest inbox = %v, %v; want the text item", it.ID, err)
	}

	job, err := s.ClaimVoice(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if job.ItemID != voiceID || job.FileID != "file-1" || job.MessageID != 42 || job.TelegramID != telegramID ||
		job.Locale != i18n.RU || job.Attempts != 0 {
		t.Fatalf("job = %+v", job)
	}
	if _, err := s.ClaimVoice(ctx); !errors.Is(err, ErrNoVoiceJob) {
		t.Fatalf("second claim = %v, want ErrNoVoiceJob while it is being transcribed", err)
	}

	// A failed attempt is counted and due again at retryAt.
	if err := s.RetryVoice(ctx, voiceID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimVoice(ctx); !errors.Is(err, ErrNoVoiceJob) {
		t.Fatalf("claim before retryAt = %v, want ErrNoVoiceJob", err)
	}
	if err := s.RetryVoice(ctx, voiceID, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if job, err = s.ClaimVoice(ctx); err != nil || job.ItemID != voiceID || job.Attempts != 2 {
		t.Fatalf("claim after retryAt = %+v, %v; want the voice item with 2 attempts", job, err)
	}

	if err := s.CompleteVoice(ctx, voiceID, "  buy milk "); err != nil {
		t.Fatal(err)
	}
	if it, err := s.OldestInbox(ctx, u.ID); err != nil || it.ID != voiceID || it.Content != "buy milk" {
		t.Fatalf("oldest inbox = %+v, %v; want the transcribed voice item", it, err)
	}
	if _, err := s.ClaimVoice(ctx); !errors.Is(err, ErrNoVoiceJob) {
		t.Fatalf("claim after completion = %v, want ErrNoVoiceJob", err)
	}
}

// A voice message whose worker died is claimed again once its lease runs out.
func TestVoiceLeaseExpires(t *testing.T) {
	pool := postgrestest.Open(t)
	ctx := t.Context()
	u, err := identity.NewService(pool, &wakes{}).RegisterTelegram(ctx, rand.Int64N(1<<40), i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	s := NewService(pool, &wakes{})

	id, err := s.CaptureVoice(ctx, u.ID, "file-2", 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimVoice(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE items SET transcription_started_at = now() - interval '6 minutes' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if job, err := s.ClaimVoice(ctx); err != nil || job.ItemID != id {
		t.Fatalf("claim after the lease = %+v, %v; want the voice item again", job, err)
	}

	if err := s.DropVoice(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Item(ctx, u.ID, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dropped item: %v, want ErrNotFound", err)
	}
}
