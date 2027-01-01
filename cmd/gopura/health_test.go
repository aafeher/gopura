package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aafeher/gopura/internal/config"
)

func runHealthAt(t *testing.T, address string) (code int, stdout, stderr string) {
	t.Helper()
	var out, problems bytes.Buffer
	code = run(t.Context(), []string{"health"}, []string{"GOPURA_INTERNAL_LISTEN=" + address}, nil, &out, &problems)
	return code, out.String(), problems.String()
}

func TestHealthFailsWithoutAPortal(t *testing.T) {
	// Nothing listens on port 1.
	if code, _, stderr := runHealthAt(t, "127.0.0.1:1"); code != 1 || !strings.Contains(stderr, "ask the portal") {
		t.Errorf("exit code = %d, standard error = %q, want 1 and the reason", code, stderr)
	}
}

func TestHealthRefusesWrongSettings(t *testing.T) {
	if code, _, stderr := runHealthAt(t, "nowhere"); code != 1 || !strings.Contains(stderr, "GOPURA_INTERNAL_LISTEN") {
		t.Errorf("exit code = %d, standard error = %q, want 1 and the setting", code, stderr)
	}
}

func TestHealthFollowsThePortal(t *testing.T) {
	for name, listen := range map[string]string{"loopback": "127.0.0.1:0", "every address": ":0"} {
		t.Run(name, func(t *testing.T) {
			var failure error
			s, err := listenOn(t, listen, func(context.Context) error { return failure })
			if err != nil {
				t.Fatal(err)
			}
			_, port, err := net.SplitHostPort(s.internal.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			address := strings.TrimSuffix(listen, "0") + port
			failure = errors.New("no database")
			stop, result := start(t, s)
			if code, stdout, stderr := runHealthAt(t, address); code != 1 || stdout != "" || !strings.Contains(stderr, "not ready") {
				t.Errorf("without a database: exit code = %d, output = %q, %q, want 1", code, stdout, stderr)
			}
			failure = nil
			if code, stdout, stderr := runHealthAt(t, address); code != 1 || stdout != "" || !strings.Contains(stderr, "sign-in is not set up") {
				t.Errorf("before the sign-in is set up: exit code = %d, output = %q, %q, want 1", code, stdout, stderr)
			}
			s.health.SetUp()
			if code, stdout, stderr := runHealthAt(t, address); code != 0 || stdout != "ready\n" {
				t.Errorf("exit code = %d, output = %q, %q, want 0", code, stdout, stderr)
			}
			stop()
			if err := <-result; err != nil {
				t.Error(err)
			}
			if code, _, _ := runHealthAt(t, address); code != 1 {
				t.Errorf("after the stop: exit code = %d, want 1", code)
			}
		})
	}
}

// Any answer other than 200 means not ready.
func TestHealthRefusesAnotherAnswer(t *testing.T) {
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	if code, _, _ := runHealthAt(t, other.Listener.Addr().String()); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

func listenOn(t *testing.T, internal string, ready func(context.Context) error) (*servers, error) {
	t.Helper()
	cfg := config.Config{Listen: "127.0.0.1:0", InternalListen: internal}
	return listen(t.Context(), cfg, quiet(), http.NotFoundHandler(), ready)
}
