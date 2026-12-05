// Package ops serves the operational HTTP endpoints used by Kubernetes probes.
package ops

import (
	"net/http"
	"sync/atomic"
)

// Handler serves /healthz and /readyz.
//
// Neither endpoint touches the database: probes run every few seconds and
// would keep a scale-to-zero database awake.
type Handler struct {
	ready atomic.Bool
	mux   *http.ServeMux
}

// NewHandler returns a handler that reports not-ready until SetReady is called.
func NewHandler() *Handler {
	h := &Handler{mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /healthz", h.healthz)
	h.mux.HandleFunc("GET /readyz", h.readyz)
	return h
}

// SetReady marks the process as ready to serve.
func (h *Handler) SetReady() { h.ready.Store(true) }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) readyz(w http.ResponseWriter, _ *http.Request) {
	if !h.ready.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}
