package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/aafeher/gopura/internal/api"
	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/store"
	"github.com/aafeher/gopura/internal/store/storetest"
)

var anyPort = config.Config{Listen: "127.0.0.1:0", InternalListen: "127.0.0.1:0"}

func reachable(context.Context) error { return nil }

// installed returns a migrated database, and the settings of a portal that uses it on free ports.
func installed(t *testing.T) (storetest.Database, []string) {
	t.Helper()
	db := storetest.New(t)
	if err := store.Migrate(t.Context(), db.Owner, quiet()); err != nil {
		t.Fatal(err)
	}
	return db, settings(t, db.App)
}

func settings(t *testing.T, db config.Database) []string {
	t.Helper()
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte(db.Password.Reveal()), 0o600); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte(strings.Repeat("a", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{
		"GOPURA_LISTEN=127.0.0.1:0", "GOPURA_INTERNAL_LISTEN=localhost:0",
		// Nothing listens on port 1.
		"GOPURA_KEYCLOAK_URL=http://127.0.0.1:1", "GOPURA_URL=https://gopura.test", "GOPURA_KEY_FILE=" + key, "GOPURA_KEYCLOAK_SETUP_SECRET_FILE=" + key,
		"GOPURA_DATABASE_URL=" + db.URL, "GOPURA_DATABASE_PASSWORD_FILE=" + password,
	}
}

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func get(t *testing.T, addr net.Addr, path string) (int, error) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr.String()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode, response.Body.Close()
}

// start runs the servers and returns a function that stops them and gives the result.
func start(t *testing.T, s *servers) (stop context.CancelFunc, result <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.run(ctx) }()
	return cancel, done
}

func TestHealthIsNotOnThePublicAddress(t *testing.T) {
	s, err := listen(t.Context(), anyPort, quiet(), portal(t), reachable)
	if err != nil {
		t.Fatal(err)
	}
	s.metrics = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	s.health.SetUp()
	stop, result := start(t, s)
	for _, path := range []string{"/health/live", "/health/ready", "/health/set-up", "/metrics"} {
		if code, err := get(t, s.public.Addr(), path); err != nil || code != http.StatusNotFound {
			t.Errorf("public %s = %d, %v, want 404", path, code, err)
		}
		if code, err := get(t, s.internal.Addr(), path); err != nil || code != http.StatusOK {
			t.Errorf("internal %s = %d, %v, want 200", path, code, err)
		}
	}
	stop()
	if err := <-result; err != nil {
		t.Errorf("run() = %v", err)
	}
}

func TestStopFinishesRunningRequests(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	slow := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusTeapot)
	})
	s, err := listen(t.Context(), anyPort, quiet(), slow, reachable)
	if err != nil {
		t.Fatal(err)
	}
	stop, result := start(t, s)

	type answer struct {
		code int
		err  error
	}
	answers := make(chan answer, 1)
	go func() {
		code, err := get(t, s.public.Addr(), "/")
		answers <- answer{code, err}
	}()
	<-entered
	stop()

	// The internal address answers until the end, and says that no more work is welcome.
	for {
		code, err := get(t, s.internal.Addr(), "/health/ready")
		if err != nil {
			t.Fatalf("internal address while stopping: %v", err)
		}
		if code == http.StatusServiceUnavailable {
			break
		}
	}
	select {
	case err := <-result:
		t.Fatalf("run() ended with %v while a request was running", err)
	default:
	}

	close(release)
	if got := <-answers; got.err != nil || got.code != http.StatusTeapot {
		t.Errorf("running request = %d, %v, want it finished", got.code, got.err)
	}
	if err := <-result; err != nil {
		t.Errorf("run() = %v", err)
	}
	if _, err := get(t, s.public.Addr(), "/"); err == nil {
		t.Error("the public address still answers after the end")
	}
}

func TestStopGivesUpAfterTheTimeout(t *testing.T) {
	entered, aborted := make(chan struct{}), make(chan struct{})
	stuck := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(aborted)
	})
	s, err := listen(t.Context(), anyPort, quiet(), stuck, reachable)
	if err != nil {
		t.Fatal(err)
	}
	s.stopTimeout = 10 * time.Millisecond
	stop, result := start(t, s)
	go func() { _, _ = get(t, s.public.Addr(), "/") }()
	<-entered
	stop()
	if err := <-result; err == nil {
		t.Error("run() = nil, want an error about the aborted request")
	}
	select {
	case <-aborted:
	case <-time.After(5 * time.Second):
		t.Error("the request was not aborted")
	}
}

func TestListenRefusesAnAddressInUse(t *testing.T) {
	first, err := listen(t.Context(), anyPort, quiet(), portal(t), reachable)
	if err != nil {
		t.Fatal(err)
	}
	defer first.close()
	free, err := listen(t.Context(), anyPort, quiet(), portal(t), reachable)
	if err != nil {
		t.Fatal(err)
	}
	free.close()
	taken := config.Config{Listen: free.public.Addr().String(), InternalListen: first.internal.Addr().String()}
	if _, err := listen(t.Context(), taken, quiet(), portal(t), reachable); err == nil {
		t.Error("no error")
	}
	again, err := listen(t.Context(), config.Config{Listen: taken.Listen, InternalListen: "127.0.0.1:0"}, quiet(), portal(t), reachable)
	if err != nil {
		t.Fatalf("the public address was not released: %v", err)
	}
	again.close()
}

func TestRunEndsWhenOneServerFails(t *testing.T) {
	s, err := listen(t.Context(), anyPort, quiet(), portal(t), reachable)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.internal.Close()
	if err := s.run(t.Context()); err == nil {
		t.Error("run() = nil, want an error")
	}
	if _, err := get(t, s.public.Addr(), "/"); err == nil {
		t.Error("the public address still answers")
	}
}

func TestServersHaveTimeouts(t *testing.T) {
	server := (&servers{logger: quiet()}).newServer(portal(t))
	for name, timeout := range map[string]time.Duration{
		"ReadHeaderTimeout": server.ReadHeaderTimeout,
		"ReadTimeout":       server.ReadTimeout,
		"WriteTimeout":      server.WriteTimeout,
		"IdleTimeout":       server.IdleTimeout,
	} {
		if timeout <= 0 {
			t.Errorf("%s is not set", name)
		}
	}
}

func TestServeRefusesWrongSettings(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"serve"}, []string{"GOPURA_LOG_LEVEL=loud"}, nil, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "GOPURA_LOG_LEVEL") {
		t.Errorf("standard error = %q, want it to name the setting", stderr.String())
	}
}

func TestServeUsesTheLogLevel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr bytes.Buffer
	_, environ := installed(t)
	environ = append(environ, "GOPURA_LOG_LEVEL=error")
	if code := run(ctx, []string{"serve"}, environ, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0, standard error: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("log = %q, want nothing below the level error", stdout.String())
	}
}

func TestServeLogsJSON(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr bytes.Buffer
	_, environ := installed(t)
	if code := run(ctx, []string{"serve"}, environ, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0, standard error: %s", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) < 2 {
		t.Errorf("log = %q, want start and end", stdout.String())
	}
	for _, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Errorf("log line %q: %v", line, err)
		}
	}
}

func TestTheSignInEngineIsTriedUntilItAnswers(t *testing.T) {
	var log bytes.Buffer
	attempts := 0
	setUpSignIn(t.Context(), slog.New(slog.NewTextHandler(&log, nil)), "It is not ready.", func(context.Context) error {
		attempts++
		if attempts < 4 {
			return errors.New("closed")
		}
		return nil
	}, time.Microsecond)
	if attempts != 4 {
		t.Errorf("attempts = %d, want 4", attempts)
	}
	if got := strings.Count(log.String(), "closed"); got != 1 {
		t.Errorf("the reason is %d times in the log, want once: %s", got, log.String())
	}
	if !strings.Contains(log.String(), "It is not ready. Trying again.") {
		t.Errorf("log = %q, want what the failure means", log.String())
	}
}

// closer is a log that closes the channel at its first line.
type closer chan struct{}

func (c closer) Write(line []byte) (int, error) {
	close(c)
	return len(line), nil
}

func TestTheSignInEngineIsNotWaitedForAtTheEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	tried, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		setUpSignIn(ctx, slog.New(slog.NewTextHandler(closer(tried), nil)), "It is not ready.", func(context.Context) error {
			return errors.New("closed")
		}, time.Hour)
	}()
	// The pause begins right after the log says why.
	<-tried
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("it still waits")
	}
}

func TestServeRefusesTheOwnerOfTheDatabase(t *testing.T) {
	db, _ := installed(t)
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"serve"}, settings(t, db.Owner), nil, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "it owns tables") {
		t.Errorf("log = %q, want the reason", stdout.String())
	}
}

func TestTheAPIIsOnThePublicAddressOnly(t *testing.T) {
	s, err := listen(t.Context(), anyPort, quiet(), portal(t), reachable)
	if err != nil {
		t.Fatal(err)
	}
	stop, result := start(t, s)
	if code, err := get(t, s.public.Addr(), "/api/v1/session"); err != nil || code != http.StatusUnauthorized {
		t.Errorf("public = %d, %v, want 401", code, err)
	}
	if code, err := get(t, s.internal.Addr(), "/api/v1/session"); err != nil || code != http.StatusNotFound {
		t.Errorf("internal = %d, %v, want 404", code, err)
	}
	stop()
	if err := <-result; err != nil {
		t.Errorf("run() = %v", err)
	}
}

// portal is the public handler with a small interface, so that the tests do not need a build.
func portal(t *testing.T) http.Handler {
	t.Helper()
	handler, err := publicHandler(quiet(), api.New(quiet(), nil, nil, nil, nil, nil, nil), fstest.MapFS{"index.html": {Data: []byte(`<html lang="en">`)}}, "en")
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func TestTheSecurityHeadersAreOnEveryPublicAnswer(t *testing.T) {
	for path, status := range map[string]int{"/": 200, "/anything": 200, "/missing.js": 404, "/api/v1/session": 401} {
		w := httptest.NewRecorder()
		portal(t).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if w.Code != status || w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s = %d, policy %q, want %d with a policy", path, w.Code, w.Header().Get("Content-Security-Policy"), status)
		}
	}
}

func TestWithoutTheInterfaceTheAPIStillWorks(t *testing.T) {
	var log bytes.Buffer
	handler, err := publicHandler(slog.New(slog.NewTextHandler(&log, nil)), api.New(quiet(), nil, nil, nil, nil, nil, nil), fstest.MapFS{}, "en")
	if err != nil {
		t.Fatal(err)
	}
	for path, status := range map[string]int{"/": 404, "/api/v1/session": 401} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if w.Code != status {
			t.Errorf("%s = %d, want %d", path, w.Code, status)
		}
	}
	if !strings.Contains(log.String(), "mise run build") {
		t.Errorf("log = %q, want how to build the interface", log.String())
	}
}

func TestThePortalIsNotHealthyBeforeThereIsAnAdministrator(t *testing.T) {
	health := api.NewHealth(quiet(), reachable)
	isSetUp := func() bool {
		response := httptest.NewRecorder()
		health.Handler().ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health/set-up", nil))
		return response.Code == http.StatusOK
	}
	attempts := 0
	// Each step fails once.
	step := func(context.Context) error {
		if isSetUp() {
			t.Errorf("healthy before attempt %d", attempts+1)
		}
		attempts++
		if attempts%2 == 1 {
			return errors.New("not yet")
		}
		return nil
	}
	setUp(t.Context(), quiet(), health, step, step, time.Millisecond)
	if attempts != 4 || !isSetUp() {
		t.Errorf("healthy = %v after %d attempts, want true after 4", isSetUp(), attempts)
	}
}

func TestAPortalThatStopsDoesNotBecomeHealthy(t *testing.T) {
	health := api.NewHealth(quiet(), reachable)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	setUp(ctx, quiet(), health, reachable, reachable, time.Millisecond)
	response := httptest.NewRecorder()
	health.Handler().ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health/set-up", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Errorf("/health/set-up = %d, want 503", response.Code)
	}
}
