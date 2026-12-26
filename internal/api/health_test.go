package api

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	tests := map[string]struct {
		stopping bool
		failure  error
		method   string
		path     string
		want     int
	}{
		"not ready while stopping":   {true, nil, http.MethodGet, "/health/ready", http.StatusServiceUnavailable},
		"alive while stopping":       {true, nil, http.MethodGet, "/health/live", http.StatusOK},
		"not ready after a failure":  {false, errors.New("lost"), http.MethodGet, "/health/ready", http.StatusServiceUnavailable},
		"alive after a failure":      {false, errors.New("lost"), http.MethodGet, "/health/live", http.StatusOK},
		"ready":                      {false, nil, http.MethodGet, "/health/ready", http.StatusOK},
		"alive":                      {false, nil, http.MethodGet, "/health/live", http.StatusOK},
		"refuses other methods":      {false, nil, http.MethodPost, "/health/ready", http.StatusMethodNotAllowed},
		"knows nothing else":         {false, nil, http.MethodGet, "/", http.StatusNotFound},
		"knows nothing below itself": {false, nil, http.MethodGet, "/health/ready/x", http.StatusNotFound},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			health := NewHealth(slog.New(slog.DiscardHandler), func(context.Context) error { return test.failure })
			if test.stopping {
				health.Stop()
			}
			response := httptest.NewRecorder()
			health.Handler().ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), test.method, test.path, nil))
			if response.Code != test.want {
				t.Errorf("status = %d, want %d", response.Code, test.want)
			}
		})
	}
}

func TestHealthLogsOnlyChanges(t *testing.T) {
	var log bytes.Buffer
	var failure error
	health := NewHealth(slog.New(slog.NewTextHandler(&log, nil)), func(context.Context) error { return failure })
	ready := func() string {
		response := httptest.NewRecorder()
		health.Handler().ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health/ready", nil))
		return response.Body.String()
	}
	ready()
	failure = errors.New("the reason")
	for range 3 {
		if body := ready(); strings.Contains(body, "the reason") {
			t.Errorf("answer = %q, want the reason only in the log", body)
		}
	}
	failure = nil
	ready()
	ready()
	if lines := strings.Split(strings.TrimSpace(log.String()), "\n"); len(lines) != 2 ||
		!strings.Contains(lines[0], "the reason") || !strings.Contains(lines[1], "ready again") {
		t.Errorf("log = %q, want one line for the failure and one for its end", log.String())
	}
}

func TestReadyDoesNotWaitForever(t *testing.T) {
	var limited bool
	health := NewHealth(slog.New(slog.DiscardHandler), func(ctx context.Context) error {
		_, limited = ctx.Deadline()
		return nil
	})
	health.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health/ready", nil))
	if !limited {
		t.Error("the check has no time limit")
	}
}

func TestTheReasonIsLoggedIfTheCallerIsGone(t *testing.T) {
	var log bytes.Buffer
	health := NewHealth(slog.New(slog.NewTextHandler(&log, nil)), func(ctx context.Context) error {
		if ctx.Err() != nil {
			return errors.New("ended with the caller")
		}
		return errors.New("the reason")
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	health.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/health/ready", nil))
	if !strings.Contains(log.String(), "the reason") {
		t.Errorf("log = %q, want the reason", log.String())
	}
}
