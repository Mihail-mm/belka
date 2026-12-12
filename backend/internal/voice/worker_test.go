package voice

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

var t0 = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

type fakeQueue struct {
	jobs      []gtd.VoiceJob
	completed map[uuid.UUID]string
	retries   map[uuid.UUID]time.Time
	dropped   []uuid.UUID
}

func (q *fakeQueue) ClaimVoice(context.Context) (gtd.VoiceJob, error) {
	if len(q.jobs) == 0 {
		return gtd.VoiceJob{}, gtd.ErrNoVoiceJob
	}
	job := q.jobs[0]
	q.jobs = q.jobs[1:]
	return job, nil
}

func (q *fakeQueue) CompleteVoice(_ context.Context, id uuid.UUID, transcript string) error {
	q.completed[id] = transcript
	return nil
}

func (q *fakeQueue) RetryVoice(_ context.Context, id uuid.UUID, at time.Time) error {
	q.retries[id] = at
	return nil
}

func (q *fakeQueue) DropVoice(_ context.Context, id uuid.UUID) error {
	q.dropped = append(q.dropped, id)
	return nil
}

type reply struct {
	chatID    int64
	messageID int
	text      string
}

type fakeTelegram struct {
	files   map[string]string
	replies []reply
}

func (f *fakeTelegram) DownloadFile(_ context.Context, fileID string) (io.ReadCloser, error) {
	audio, ok := f.files[fileID]
	if !ok {
		return nil, errors.New("file not found")
	}
	return io.NopCloser(strings.NewReader(audio)), nil
}

func (f *fakeTelegram) Reply(_ context.Context, chatID int64, messageID int, text string) error {
	f.replies = append(f.replies, reply{chatID, messageID, text})
	return nil
}

// fakeTranscriber "transcribes" audio to its upper case, or fails.
type fakeTranscriber struct{ err error }

func (f fakeTranscriber) Transcribe(_ context.Context, audio io.Reader) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	b, err := io.ReadAll(audio)
	return strings.ToUpper(string(b)), err
}

func newTestWorker(jobs []gtd.VoiceJob, tr Transcriber) (*Worker, *fakeQueue, *fakeTelegram) {
	q := &fakeQueue{jobs: jobs, completed: map[uuid.UUID]string{}, retries: map[uuid.UUID]time.Time{}}
	tg := &fakeTelegram{files: map[string]string{"f1": "buy milk"}}
	w := NewWorker(q, tg, tr, slog.New(slog.NewTextHandler(io.Discard, nil)))
	w.now = func() time.Time { return t0 }
	return w, q, tg
}

func job(attempts int) gtd.VoiceJob {
	return gtd.VoiceJob{ItemID: uuid.New(), FileID: "f1", Attempts: attempts, TelegramID: 7, MessageID: 42, Locale: i18n.EN}
}

func TestTranscriptIsSavedAndSentAsReply(t *testing.T) {
	j := job(0)
	w, q, tg := newTestWorker([]gtd.VoiceJob{j}, fakeTranscriber{})

	w.drain(t.Context())

	if got := q.completed[j.ItemID]; got != "BUY MILK" {
		t.Fatalf("saved transcript %q, want BUY MILK", got)
	}
	want := reply{7, 42, "✓ Transcribed: BUY MILK"}
	if len(tg.replies) != 1 || tg.replies[0] != want {
		t.Fatalf("replies = %+v, want %+v", tg.replies, want)
	}
}

func TestFailedTranscriptionIsRetriedLater(t *testing.T) {
	first, second := job(0), job(1)
	w, q, tg := newTestWorker([]gtd.VoiceJob{first, second}, fakeTranscriber{err: errors.New("HTTP 500")})

	w.drain(t.Context())

	if got := q.retries[first.ItemID]; !got.Equal(t0.Add(retryStep)) {
		t.Fatalf("first failure retried at %v, want %v", got, t0.Add(retryStep))
	}
	if got := q.retries[second.ItemID]; !got.Equal(t0.Add(2 * retryStep)) {
		t.Fatalf("second failure retried at %v, want %v", got, t0.Add(2*retryStep))
	}
	if len(q.dropped) != 0 || len(tg.replies) != 0 {
		t.Fatalf("dropped %v, replied %v; want neither before the last attempt", q.dropped, tg.replies)
	}
}

// After the last attempt the voice message is dropped and the user is asked to send it again.
func TestLastFailureDropsTheVoiceMessage(t *testing.T) {
	j := job(maxAttempts - 1)
	j.FileID = "gone" // Telegram no longer has the file
	w, q, tg := newTestWorker([]gtd.VoiceJob{j}, fakeTranscriber{})

	w.drain(t.Context())

	if len(q.dropped) != 1 || q.dropped[0] != j.ItemID {
		t.Fatalf("dropped %v, want %v", q.dropped, j.ItemID)
	}
	if _, retried := q.retries[j.ItemID]; retried {
		t.Fatal("retried after the last attempt")
	}
	want := reply{7, 42, i18n.T(i18n.EN, i18n.VoiceFailed)}
	if len(tg.replies) != 1 || tg.replies[0] != want {
		t.Fatalf("replies = %+v, want %+v", tg.replies, want)
	}
}

// A shutdown mid-transcription is not a failed attempt: the message is claimed again later.
func TestShutdownIsNotAFailure(t *testing.T) {
	j := job(maxAttempts - 1)
	ctx, cancel := context.WithCancel(t.Context())
	w, q, tg := newTestWorker(nil, fakeTranscriber{})
	w.transcriber = cancelingTranscriber{cancel}

	if err := w.process(ctx, j); !errors.Is(err, context.Canceled) {
		t.Fatalf("process = %v, want context.Canceled", err)
	}
	if len(q.retries) != 0 || len(q.dropped) != 0 || len(q.completed) != 0 || len(tg.replies) != 0 {
		t.Fatalf("queue %+v, replies %v; want nothing recorded", q, tg.replies)
	}
}

type cancelingTranscriber struct{ cancel context.CancelFunc }

func (c cancelingTranscriber) Transcribe(ctx context.Context, _ io.Reader) (string, error) {
	c.cancel()
	return "", ctx.Err()
}

func TestLongTranscriptIsTruncatedInTheReply(t *testing.T) {
	long := strings.Repeat("я", maxTranscriptRunes+10)
	if got := []rune(truncate(long, maxTranscriptRunes)); len(got) != maxTranscriptRunes || got[len(got)-1] != '…' {
		t.Fatalf("truncated to %d runes ending in %q", len(got), got[len(got)-1])
	}
	if truncate("short", maxTranscriptRunes) != "short" {
		t.Fatal("a short transcript was changed")
	}
}
