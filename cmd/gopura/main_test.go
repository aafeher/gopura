package main

import (
	"bytes"
	"os"
	"path/filepath"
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
			if code := run(t.Context(), test.args, nil, nil, &stdout, &stderr); code != 2 {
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
	if code := run(t.Context(), []string{"version"}, nil, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0, standard error: %s", code, stderr.String())
	}
	fields := strings.Fields(stdout.String())
	if len(fields) != 3 || fields[0] != "gopura" || fields[2] != runtime.Version() {
		t.Errorf("output = %q, want \"gopura VERSION %s\"", stdout.String(), runtime.Version())
	}
}

func TestMigrateRefusesWrongSettings(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"migrate"}, nil, nil, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "GOPURA_DATABASE_URL") {
		t.Errorf("standard error = %q, want it to name the setting", stderr.String())
	}
}

func TestMigrateReportsAnUnreachableDatabase(t *testing.T) {
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("hunter2"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	// Nothing listens on port 1.
	environ := []string{"GOPURA_DATABASE_URL=postgres://gopura@127.0.0.1:1/gopura?sslmode=disable", "GOPURA_DATABASE_PASSWORD_FILE=" + password}
	if code := run(t.Context(), []string{"migrate"}, environ, nil, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "ended with an error") || strings.Contains(stdout.String(), "hunter2") {
		t.Errorf("log = %q, want the error without the password", stdout.String())
	}
}

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"help"}, nil, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "version") {
		t.Errorf("help = %q, want it to list the commands", stdout.String())
	}
}

func TestBackupCommands(t *testing.T) {
	command := func(stdin string, args ...string) (string, string, int) {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), args, nil, strings.NewReader(stdin), &stdout, &stderr)
		return stdout.String(), stderr.String(), code
	}
	keys, _, code := command("", "new-backup-key")
	private, public, _ := strings.Cut(strings.TrimSpace(keys), "\n")
	if code != 0 || !strings.HasPrefix(private, "AGE-SECRET-KEY-PQ-1") || !strings.HasPrefix(public, "age1pq1") {
		t.Fatalf("exit code = %d, want a private and a public key", code)
	}
	if _, _, code := command("content", "encrypt-backup"); code != 2 {
		t.Errorf("without a key: exit code = %d, want 2", code)
	}
	archive, _, code := command("content", "encrypt-backup", public)
	if code != 0 {
		t.Fatalf("encrypt: exit code = %d", code)
	}
	if content, _, code := command(private+"\n"+archive, "decrypt-backup"); code != 0 || content != "content" {
		t.Errorf("decrypt: exit code = %d, content = %q", code, content)
	}
	other, _, _ := command("", "new-backup-key")
	other, _, _ = strings.Cut(other, "\n")
	if _, problem, code := command(other+"\n"+archive, "decrypt-backup"); code != 1 || !strings.Contains(problem, "does not open") {
		t.Errorf("another key: exit code = %d, standard error = %q", code, problem)
	}
}
