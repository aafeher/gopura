package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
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

// startProcess runs "gopura serve" as a process of its own and returns its public address and its log.
func startProcess(t *testing.T) (*exec.Cmd, string, *bufio.Scanner) {
	t.Helper()
	command := exec.CommandContext(t.Context(), os.Args[0], "serve") //nolint:gosec // This is the test binary itself.
	command.Env = []string{runMain + "=1", "GOPURA_LISTEN=127.0.0.1:0", "GOPURA_INTERNAL_LISTEN=localhost:0"}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	log := bufio.NewScanner(stdout)
	var started struct{ Address string }
	if !log.Scan() {
		t.Fatal("the process logged nothing")
	}
	if err := json.Unmarshal(log.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	return command, started.Address, log
}

func TestSignalStopsTheProcess(t *testing.T) {
	command, _, log := startProcess(t)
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
	command, address, log := startProcess(t)
	// A request without an end keeps the process from stopping.
	connection, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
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
	if !log.Scan() || !strings.Contains(log.Text(), `"stopping"`) {
		t.Fatalf("log line = %q, want \"stopping\"", log.Text())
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
