// Package api holds the routes that the portal answers.
package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Health answers health checks.
type Health struct {
	logger   *slog.Logger
	check    func(context.Context) error
	stopping atomic.Bool
	setUp    atomic.Bool

	mutex  sync.Mutex
	failed bool
}

const checkTimeout = 2 * time.Second

// NewHealth returns health checks that are ready while check returns no error.
func NewHealth(logger *slog.Logger, check func(context.Context) error) *Health {
	return &Health{logger: logger, check: check}
}

// Stop makes the portal report that it takes no more work.
func (h *Health) Stop() { h.stopping.Store(true) }

// SetUp makes the portal report that people can sign in. It stays so: if the sign-in engine fails later, open sessions
// still work, and the checks of the whole installation tell it.
func (h *Health) SetUp() { h.setUp.Store(true) }

// Handler returns the routes. They belong on the internal address only.
//
//   - /health/live: the process answers. If not, it must be restarted.
//   - /health/ready: the portal can take requests.
//   - /health/set-up: the sign-in has been set up since the start.
func (h *Health) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		if h.stopping.Load() {
			answer(w, http.StatusServiceUnavailable, "stopping")
			return
		}
		// The check goes on if the caller gives up first. Otherwise the reason would never be logged.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), checkTimeout)
		defer cancel()
		err := h.check(ctx)
		h.log(err)
		if err != nil {
			answer(w, http.StatusServiceUnavailable, "not ready, see the log")
			return
		}
		answer(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /health/set-up", func(w http.ResponseWriter, _ *http.Request) {
		if !h.setUp.Load() {
			answer(w, http.StatusServiceUnavailable, "the sign-in is not set up yet, see the log")
			return
		}
		answer(w, http.StatusOK, "ok")
	})
	return mux
}

// log writes only changes, because health checks repeat every few seconds.
func (h *Health) log(err error) {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	switch failed := err != nil; {
	case failed && !h.failed:
		h.logger.Error("not ready", "error", err)
	case !failed && h.failed:
		h.logger.Info("ready again")
	}
	h.failed = err != nil
}

func answer(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text+"\n")
}
