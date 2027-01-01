package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/store/storetest"
)

// The test binary behaves like gopura itself if this variable is set.
const runMain = "TEST_RUN_GOPURA_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMain) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// startProcess runs "gopura serve" as a process of its own and returns its log and its addresses.
func startProcess(t *testing.T) (*exec.Cmd, *bufio.Scanner, addresses) {
	t.Helper()
	_, environ := installed(t)
	return startProcessWith(t, environ)
}

type addresses struct{ Address, InternalAddress string }

func startProcessWith(t *testing.T, environ []string) (*exec.Cmd, *bufio.Scanner, addresses) {
	t.Helper()
	command := exec.CommandContext(t.Context(), os.Args[0], "serve") //nolint:gosec // This is the test binary itself.
	command.Env = append([]string{runMain + "=1"}, environ...)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	log := bufio.NewScanner(stdout)
	var started addresses
	// Other lines may come first, for example the warning that the interface is missing.
	for log.Scan() {
		if err := json.Unmarshal(log.Bytes(), &started); err != nil {
			t.Fatal(err)
		}
		if started.Address != "" {
			return command, log, started
		}
	}
	t.Fatal("the process did not start")
	return nil, nil, started
}

func TestSignalStopsTheProcess(t *testing.T) {
	command, log, _ := startProcess(t)
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	var last string
	for log.Scan() {
		last = log.Text()
	}
	if err := command.Wait(); err != nil {
		t.Errorf("the process ended with %v, want exit code 0", err)
	}
	if !strings.Contains(last, `"stopped"`) {
		t.Errorf("last log line = %q, want \"stopped\"", last)
	}
}

func TestSecondSignalEndsTheProcessAtOnce(t *testing.T) {
	command, log, started := startProcess(t)
	// A request without an end keeps the process from stopping.
	connection, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", started.Address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	if _, err := connection.Write([]byte("POST / HTTP/1.1\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	stopping := false
	// Another line may come first, for example that the sign-in engine does not answer.
	for !stopping && log.Scan() {
		stopping = strings.Contains(log.Text(), `"stopping"`)
	}
	if !stopping {
		t.Fatal("the process did not say that it stops")
	}

	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()
	// The first signal is given up a moment after "stopping" is logged, so one more attempt may be needed.
	again := time.NewTicker(10 * time.Millisecond)
	defer again.Stop()
	for {
		_ = command.Process.Signal(syscall.SIGTERM)
		select {
		case err := <-ended:
			exit, ok := errors.AsType[*exec.ExitError](err)
			if !ok {
				t.Fatalf("the process ended with %v, want it ended by the signal", err)
			}
			if status, ok := exit.Sys().(syscall.WaitStatus); !ok || !status.Signaled() {
				t.Errorf("the process ended with %v, want it ended by the signal", err)
			}
			return
		case <-again.C:
		}
	}
}

func TestReadyFollowsTheDatabase(t *testing.T) {
	db, environ := installed(t)
	_, _, started := startProcessWith(t, environ)
	address, err := net.ResolveTCPAddr("tcp", started.InternalAddress)
	if err != nil {
		t.Fatal(err)
	}
	want := func(path string, status int) {
		t.Helper()
		if code, err := get(t, address, path); err != nil || code != status {
			t.Errorf("%s = %d, %v, want %d", path, code, err, status)
		}
	}
	want("/health/ready", http.StatusOK)
	// There is no sign-in engine.
	want("/health/set-up", http.StatusServiceUnavailable)
	reconnect := db.Disconnect(t)
	want("/health/ready", http.StatusServiceUnavailable)
	want("/health/live", http.StatusOK)
	reconnect()
	// The pool can hold several dead connections, and each is noticed when it is used.
	for range 10 {
		if code, _ := get(t, address, "/health/ready"); code == http.StatusOK {
			return
		}
	}
	t.Error("still not ready after the database came back")
}

func TestAHangingDatabaseDoesNotDelayTheStop(t *testing.T) {
	db, _ := installed(t)
	proxy := storetest.NewProxy(t, db.App, "")
	command, _, started := startProcessWith(t, settings(t, proxy.Database))
	address, err := net.ResolveTCPAddr("tcp", started.InternalAddress)
	if err != nil {
		t.Fatal(err)
	}
	proxy.Hang()
	if code, err := get(t, address, "/health/ready"); err != nil || code != http.StatusServiceUnavailable {
		t.Errorf("/health/ready = %d, %v, want 503", code, err)
	}
	begin := time.Now()
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err != nil {
		t.Errorf("the process ended with %v, want exit code 0", err)
	}
	if took := time.Since(begin); took > 4*time.Second {
		t.Errorf("the stop took %s", took)
	}
}
