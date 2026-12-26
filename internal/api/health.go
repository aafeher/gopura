// Package api holds the routes that the portal answers.
package api

import (
	"io"
	"net/http"
	"sync/atomic"
)

// Health answers health checks. The zero value is ready.
type Health struct {
	stopping atomic.Bool
}

// Stop makes the portal report that it takes no more work.
func (h *Health) Stop() { h.stopping.Store(true) }

// Handler returns the routes. They belong on the internal address only.
//
//   - /health/live: the process answers. If not, it must be restarted.
//   - /health/ready: the portal can take requests.
func (h *Health) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, _ *http.Request) {
		if h.stopping.Load() {
			answer(w, http.StatusServiceUnavailable, "stopping")
			return
		}
		answer(w, http.StatusOK, "ok")
	})
	return mux
}

func answer(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text+"\n")
}
