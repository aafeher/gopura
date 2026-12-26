package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func TestRunRefusesWrongUse(t *testing.T) {
	tests := map[string]struct {
		args []string
		want string
	}{
		"no command":          {nil, "Usage"},
		"unknown command":     {[]string{"fly"}, `unknown command "fly"`},
		"argument to version": {[]string{"version", "now"}, "takes no arguments"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(t.Context(), test.args, nil, &stdout, &stderr); code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if stdout.Len() != 0 {
				t.Errorf("standard output = %q, want nothing", stdout.String())
			}
			if !strings.Contains(stderr.String(), test.want) {
				t.Errorf("standard error = %q, want it to contain %q", stderr.String(), test.want)
			}
		})
	}
}

func TestRunVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"version"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0, standard error: %s", code, stderr.String())
	}
	fields := strings.Fields(stdout.String())
	if len(fields) != 3 || fields[0] != "gopura" || fields[2] != runtime.Version() {
		t.Errorf("output = %q, want \"gopura VERSION %s\"", stdout.String(), runtime.Version())
	}
}

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"help"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "version") {
		t.Errorf("help = %q, want it to list the commands", stdout.String())
	}
}
