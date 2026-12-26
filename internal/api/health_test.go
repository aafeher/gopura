package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	tests := map[string]struct {
		stopping bool
		method   string
		path     string
		want     int
	}{
		"not ready while stopping":   {true, http.MethodGet, "/health/ready", http.StatusServiceUnavailable},
		"alive while stopping":       {true, http.MethodGet, "/health/live", http.StatusOK},
		"ready":                      {false, http.MethodGet, "/health/ready", http.StatusOK},
		"alive":                      {false, http.MethodGet, "/health/live", http.StatusOK},
		"refuses other methods":      {false, http.MethodPost, "/health/ready", http.StatusMethodNotAllowed},
		"knows nothing else":         {false, http.MethodGet, "/", http.StatusNotFound},
		"knows nothing below itself": {false, http.MethodGet, "/health/ready/x", http.StatusNotFound},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var health Health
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
