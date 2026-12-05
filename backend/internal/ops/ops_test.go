package ops

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func status(t *testing.T, h http.Handler, path string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	return rec.Code
}

func TestHealthzAlwaysOK(t *testing.T) {
	h := NewHandler()
	if got := status(t, h, "/healthz"); got != http.StatusOK {
		t.Fatalf("/healthz = %d, want %d", got, http.StatusOK)
	}
}

func TestReadyzFollowsReadiness(t *testing.T) {
	h := NewHandler()
	if got := status(t, h, "/readyz"); got != http.StatusServiceUnavailable {
		t.Fatalf("/readyz before SetReady = %d, want %d", got, http.StatusServiceUnavailable)
	}

	h.SetReady()

	if got := status(t, h, "/readyz"); got != http.StatusOK {
		t.Fatalf("/readyz after SetReady = %d, want %d", got, http.StatusOK)
	}
}
