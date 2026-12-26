package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadRefuses(t *testing.T) {
	existing := writeFile(t, ":80")
	tests := map[string]struct {
		environ []string
		want    string
	}{
		"address without port":   {[]string{"GOPURA_LISTEN=localhost"}, "GOPURA_LISTEN"},
		"port that is no number": {[]string{"GOPURA_LISTEN=localhost:http"}, "GOPURA_LISTEN"},
		"port out of range":      {[]string{"GOPURA_INTERNAL_LISTEN=:65536"}, "GOPURA_INTERNAL_LISTEN"},
		"same address twice":     {[]string{"GOPURA_LISTEN=:80", "GOPURA_INTERNAL_LISTEN=:80"}, "must differ"},
		"unknown log level":      {[]string{"GOPURA_LOG_LEVEL=loud"}, "GOPURA_LOG_LEVEL"},
		"empty value":            {[]string{"GOPURA_LOG_LEVEL="}, "empty"},
		"unknown setting":        {[]string{"GOPURA_LISTN=:80"}, "GOPURA_LISTN"},
		"value and file":         {[]string{"GOPURA_LISTEN=:80", "GOPURA_LISTEN_FILE=" + existing}, "both set"},
		"missing file":           {[]string{"GOPURA_LISTEN_FILE=/does/not/exist"}, "GOPURA_LISTEN_FILE"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(test.environ)
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %q, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestLoadNamesEveryProblem(t *testing.T) {
	_, err := Load([]string{"GOPURA_LISTEN=x", "GOPURA_LOG_LEVEL=loud", "GOPURA_OTHER=1"})
	if err == nil {
		t.Fatal("no error")
	}
	for _, name := range []string{"GOPURA_LISTEN", "GOPURA_LOG_LEVEL", "GOPURA_OTHER"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error = %q, want it to name %s", err, name)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	got, err := Load([]string{"HOME=/root"})
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Listen: "127.0.0.1:8080", InternalListen: "127.0.0.1:8081", LogLevel: slog.LevelInfo}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadValuesAndFiles(t *testing.T) {
	got, err := Load([]string{
		"GOPURA_LISTEN=[::]:80",
		"GOPURA_INTERNAL_LISTEN_FILE=" + writeFile(t, ":81\n"),
		"GOPURA_LOG_LEVEL=debug",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Listen: "[::]:80", InternalListen: ":81", LogLevel: slog.LevelDebug}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestSecretIsRefusedInTheEnvironment(t *testing.T) {
	r := newReader([]string{"GOPURA_KEY=hunter2"})
	r.secret("GOPURA_KEY")
	err := r.err()
	if err == nil || !strings.Contains(err.Error(), "GOPURA_KEY_FILE") {
		t.Fatalf("error = %v, want it to name GOPURA_KEY_FILE", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error %q contains the secret", err)
	}
}

func TestSecretInPlaceOfItsFileIsNotPrinted(t *testing.T) {
	r := newReader([]string{"GOPURA_KEY_FILE=hunter2"})
	r.secret("GOPURA_KEY")
	err := r.err()
	if err == nil || !strings.Contains(err.Error(), "GOPURA_KEY_FILE") {
		t.Fatalf("error = %v, want it to name GOPURA_KEY_FILE", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error %q contains the secret", err)
	}
}

func TestSecretMustExist(t *testing.T) {
	for name, environ := range map[string][]string{
		"not set":    nil,
		"empty file": {"GOPURA_KEY_FILE=" + writeFile(t, "\n")},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReader(environ)
			r.secret("GOPURA_KEY")
			if r.err() == nil {
				t.Error("no error")
			}
		})
	}
}

func TestSecretIsNeverPrinted(t *testing.T) {
	r := newReader([]string{"GOPURA_KEY_FILE=" + writeFile(t, "hunter2\n")})
	secret := r.secret("GOPURA_KEY")
	if err := r.err(); err != nil {
		t.Fatal(err)
	}
	if secret.Reveal() != "hunter2" {
		t.Fatalf("Reveal() = %q", secret.Reveal())
	}

	var out bytes.Buffer
	inside := struct{ Key Secret }{secret}
	hidden := struct{ key Secret }{secret}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		_, _ = fmt.Fprintf(&out, strings.Repeat(verb, 5)+"\n", secret, &secret, inside, hidden, &hidden)
	}
	_, _ = fmt.Fprintln(&out, secret.String())
	encoded, err := json.Marshal(inside)
	if err != nil {
		t.Fatal(err)
	}
	out.Write(encoded)
	for _, handler := range []slog.Handler{slog.NewJSONHandler(&out, nil), slog.NewTextHandler(&out, nil)} {
		slog.New(handler).Info("test", "secret", secret, "pointer", &secret, "inside", inside, "hidden", hidden)
	}

	for _, leak := range []string{"hunter2", fmt.Sprintf("%x", "hunter2"), "104 117 110"} {
		if strings.Contains(out.String(), leak) {
			t.Errorf("output contains %q:\n%s", leak, out.String())
		}
	}
	if !strings.Contains(out.String(), "[redacted]") {
		t.Errorf("output does not contain [redacted]:\n%s", out.String())
	}
}
