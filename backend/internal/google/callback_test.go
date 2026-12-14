package google

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

type connectFunc func(ctx context.Context, state, code string) (Owner, error)

func (f connectFunc) Connect(ctx context.Context, state, code string) (Owner, error) {
	return f(ctx, state, code)
}

type sentText struct {
	telegramID int64
	text       string
}

type fakeMessenger struct{ sent []sentText }

func (m *fakeMessenger) SendText(_ context.Context, telegramID int64, text string) error {
	m.sent = append(m.sent, sentText{telegramID, text})
	return nil
}

func TestCallback(t *testing.T) {
	owner := Owner{UserID: uuid.New(), TelegramID: 42, Locale: i18n.RU, Timezone: "UTC"}
	tests := []struct {
		name       string
		query      string
		connectErr error
		wantStatus int
		wantPage   string
		wantSent   bool
	}{
		{name: "connected", query: "state=s&code=c", wantStatus: http.StatusOK, wantPage: pageConnected, wantSent: true},
		{name: "cancelled", query: "error=access_denied&state=s", wantStatus: http.StatusOK, wantPage: pageCancelled},
		{name: "expired", query: "state=s&code=c", connectErr: ErrStateNotFound, wantStatus: http.StatusBadRequest, wantPage: pageExpired},
		{name: "scopes", query: "state=s&code=c", connectErr: ErrScopesMissing, wantStatus: http.StatusBadRequest, wantPage: pageScopes},
		{name: "failed", query: "state=s&code=c", connectErr: errors.New("google is down"), wantStatus: http.StatusInternalServerError, wantPage: pageFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			connect := connectFunc(func(_ context.Context, state, code string) (Owner, error) {
				if state != "s" || code != "c" {
					t.Fatalf("Connect(%q, %q), want (s, c)", state, code)
				}
				return owner, tt.connectErr
			})
			m := &fakeMessenger{}
			h := NewCallbackHandler(connect, m, slog.New(slog.NewTextHandler(io.Discard, nil)))

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, CallbackPath+"?"+tt.query, nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if rec.Body.String() != tt.wantPage {
				t.Fatalf("page = %q, want %q", rec.Body.String(), tt.wantPage)
			}
			var want []sentText
			if tt.wantSent {
				want = []sentText{{owner.TelegramID, i18n.T(i18n.RU, i18n.GoogleConnected)}}
			}
			if len(m.sent) != len(want) || (len(want) == 1 && m.sent[0] != want[0]) {
				t.Fatalf("sent = %+v, want %+v", m.sent, want)
			}
		})
	}
}
