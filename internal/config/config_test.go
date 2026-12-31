package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const databaseURL = "postgres://gopura_app@db/gopura?sslmode=disable"

// withDatabase adds the settings that every command needs.
func withDatabase(t *testing.T, environ ...string) []string {
	t.Helper()
	return append(environ, "GOPURA_DATABASE_URL="+databaseURL, "GOPURA_DATABASE_PASSWORD_FILE="+writeFile(t, "hunter2\n"))
}

const (
	keycloakURL = "http://keycloak:8080"
	portalURL   = "https://gopura.example.org"
)

var installation = strings.Repeat("0f", 32)

// withEverything adds the settings that the portal needs.
func withEverything(t *testing.T, environ ...string) []string {
	t.Helper()
	return append(withDatabase(t, environ...), "GOPURA_KEYCLOAK_URL="+keycloakURL, "GOPURA_URL="+portalURL,
		"GOPURA_KEY_FILE="+writeFile(t, installation+"\n"), "GOPURA_KEYCLOAK_SETUP_SECRET_FILE="+writeFile(t, "hunter3\n"))
}

func checkKeycloak(t *testing.T, got Keycloak) {
	t.Helper()
	if got.URL != keycloakURL || got.Key.Reveal() != installation || got.SetupSecret.Reveal() != "hunter3" {
		t.Errorf("keycloak = %+v", got)
	}
}

func TestLoadRefusesTheAddressOfTheEngine(t *testing.T) {
	for name, address := range map[string]string{
		"other scheme": "ftp://keycloak", "no scheme": "keycloak:8080", "no host": "http://:8080",
		"password": "http://me:hunter4@keycloak:8080", "path": "http://keycloak/realms", "query": "http://keycloak?hunter4",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(withDatabase(t, "GOPURA_KEYCLOAK_URL="+address,
				"GOPURA_KEY_FILE="+writeFile(t, installation), "GOPURA_KEYCLOAK_SETUP_SECRET_FILE="+writeFile(t, "x")))
			if err == nil || !strings.Contains(err.Error(), "GOPURA_KEYCLOAK_URL") {
				t.Fatalf("error = %v, want it to name GOPURA_KEYCLOAK_URL", err)
			}
			if strings.Contains(err.Error(), "hunter4") {
				t.Errorf("error %q contains a password", err)
			}
		})
	}
}

func TestLoadRefusesAWeakKey(t *testing.T) {
	for _, key := range []string{"hunter4", installation[1:], installation + "0", strings.Repeat("X", 64)} {
		_, err := Load(withDatabase(t, "GOPURA_KEYCLOAK_URL="+keycloakURL,
			"GOPURA_KEY_FILE="+writeFile(t, key), "GOPURA_KEYCLOAK_SETUP_SECRET_FILE="+writeFile(t, "x")))
		if err == nil || !strings.Contains(err.Error(), "GOPURA_KEY_FILE") {
			t.Fatalf("error = %v, want it to name GOPURA_KEY_FILE", err)
		}
		if strings.Contains(err.Error(), key) {
			t.Errorf("error %q contains the key", err)
		}
	}
}

func TestTheAddressForTheEngine(t *testing.T) {
	const name = "GOPURA_KEYCLOAK_NOTIFY_URL"
	for _, address := range []string{"", "gopura:8080", "ftp://gopura", "http://gopura:8080/api", "http://me:hunter4@gopura"} {
		_, err := Load(withEverything(t, name+"="+address))
		if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "hunter4") {
			t.Errorf("%q: error = %v, want it to name %s only", address, err, name)
		}
	}
	got, err := Load(withEverything(t, name+"=http://gopura:8080/"))
	if err != nil || got.Keycloak.NotifyURL != "http://gopura:8080" {
		t.Errorf("NotifyURL = %q, %v", got.Keycloak.NotifyURL, err)
	}
}

func TestLoadNeedsTheEngine(t *testing.T) {
	_, err := Load(withDatabase(t))
	if err == nil {
		t.Fatal("no error")
	}
	for _, name := range []string{"GOPURA_KEYCLOAK_URL", "GOPURA_KEY_FILE", "GOPURA_KEYCLOAK_SETUP_SECRET_FILE"} {
		if !strings.Contains(err.Error(), name+": not set") {
			t.Errorf("error = %q, want it to name %s", err, name)
		}
	}
}

// A server without a time zone of its own calls it UTC, and the image of the portal is one.
func TestLoadTimeZoneOfTheServer(t *testing.T) {
	local := time.Local
	t.Cleanup(func() { time.Local = local })
	time.Local = time.UTC
	got, err := Load(withEverything(t, "GOPURA_TIME_ZONE=UTC"))
	if err != nil {
		t.Fatal(err)
	}
	if zone := got.TimeZone.String(); zone != "UTC" {
		t.Errorf("the time zone is %s", zone)
	}
	if _, err := Load(withEverything(t, "GOPURA_TIME_ZONE=Local")); err == nil {
		t.Error("the time zone of the server is accepted")
	}
}

func checkDatabase(t *testing.T, got Database) {
	t.Helper()
	if got.URL != databaseURL || got.Password.Reveal() != "hunter2" {
		t.Errorf("database = %+v", got)
	}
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
		"unknown time zone":      {[]string{"GOPURA_TIME_ZONE=Europe/Nowhere"}, "not a time zone"},
		"zone of the server":     {[]string{"GOPURA_TIME_ZONE=Local"}, "not a time zone"},
		"zone outside":           {[]string{"GOPURA_TIME_ZONE=../UTC"}, "not a time zone"},
		"unknown language":       {[]string{"GOPURA_LANGUAGE=de"}, "none of en, hu"},
		"unknown log level":      {[]string{"GOPURA_LOG_LEVEL=loud"}, "GOPURA_LOG_LEVEL"},
		"empty value":            {[]string{"GOPURA_LOG_LEVEL="}, "empty"},
		"proxy without type":     {[]string{"GOPURA_PROXY=proxy"}, "GOPURA_CERTIFICATE: not set"},
		"proxy with a port":      {[]string{"GOPURA_PROXY=proxy:443", "GOPURA_CERTIFICATE=own"}, "not a host name"},
		"unknown certificate":    {[]string{"GOPURA_CERTIFICATE=none"}, "none of automatic, own, behind-proxy"},
		"unknown setting":        {[]string{"GOPURA_LISTN=:80"}, "GOPURA_LISTN"},
		"value and file":         {[]string{"GOPURA_LISTEN=:80", "GOPURA_LISTEN_FILE=" + existing}, "both set"},
		"missing file":           {[]string{"GOPURA_LISTEN_FILE=/does/not/exist"}, "GOPURA_LISTEN_FILE"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(withEverything(t, test.environ...))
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
	got, err := Load(withEverything(t, "HOME=/root"))
	if err != nil {
		t.Fatal(err)
	}
	checkDatabase(t, got.Database)
	checkKeycloak(t, got.Keycloak)
	want := Config{URL: portalURL, Database: got.Database, Keycloak: got.Keycloak, Listen: "127.0.0.1:8080", InternalListen: "127.0.0.1:8081", LogLevel: slog.LevelInfo, Language: "en", TimeZone: time.UTC}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadReadsTheEntrance(t *testing.T) {
	for certificate, encrypted := range map[string]bool{"automatic": true, "own": true, "behind-proxy": false} {
		got, err := Load(withEverything(t, "GOPURA_PROXY=proxy", "GOPURA_CERTIFICATE="+certificate, "GOPURA_STATUS_FOLDER=/run/status"))
		if want := (Entrance{Proxy: "proxy", TLS: encrypted}); err != nil || got.Entrance != want || got.StatusFolder != "/run/status" {
			t.Errorf("%s: %+v, %q, %v", certificate, got.Entrance, got.StatusFolder, err)
		}
	}
}

func TestLoadValuesAndFiles(t *testing.T) {
	got, err := Load(withEverything(t,
		"GOPURA_LISTEN=[::]:80",
		"GOPURA_INTERNAL_LISTEN_FILE="+writeFile(t, ":81\n"),
		"GOPURA_LOG_LEVEL=debug",
		"GOPURA_LANGUAGE=hu",
		"GOPURA_TIME_ZONE=Europe/Budapest",
	))
	if err != nil {
		t.Fatal(err)
	}
	checkDatabase(t, got.Database)
	checkKeycloak(t, got.Keycloak)
	if zone := got.TimeZone.String(); zone != "Europe/Budapest" {
		t.Errorf("the time zone is %s", zone)
	}
	want := Config{URL: portalURL, Database: got.Database, Keycloak: got.Keycloak, Listen: "[::]:80", InternalListen: ":81", LogLevel: slog.LevelDebug, Language: "hu", TimeZone: got.TimeZone}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestSecretIsRefusedInTheEnvironment(t *testing.T) {
	r := newReader([]string{"GOPURA_DATABASE_PASSWORD=hunter2"})
	r.secret("GOPURA_DATABASE_PASSWORD")
	err := r.err()
	if err == nil || !strings.Contains(err.Error(), "GOPURA_DATABASE_PASSWORD_FILE") {
		t.Fatalf("error = %v, want it to name GOPURA_DATABASE_PASSWORD_FILE", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error %q contains the secret", err)
	}
}

func TestSecretInPlaceOfItsFileIsNotPrinted(t *testing.T) {
	r := newReader([]string{"GOPURA_DATABASE_PASSWORD_FILE=hunter2"})
	r.secret("GOPURA_DATABASE_PASSWORD")
	err := r.err()
	if err == nil || !strings.Contains(err.Error(), "GOPURA_DATABASE_PASSWORD_FILE") {
		t.Fatalf("error = %v, want it to name GOPURA_DATABASE_PASSWORD_FILE", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error %q contains the secret", err)
	}
}

func TestSecretMustExist(t *testing.T) {
	for name, environ := range map[string][]string{
		"not set":    nil,
		"empty file": {"GOPURA_DATABASE_PASSWORD_FILE=" + writeFile(t, "\n")},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReader(environ)
			r.secret("GOPURA_DATABASE_PASSWORD")
			if r.err() == nil {
				t.Error("no error")
			}
		})
	}
}

func TestSecretIsNeverPrinted(t *testing.T) {
	r := newReader([]string{"GOPURA_DATABASE_PASSWORD_FILE=" + writeFile(t, "hunter2\n")})
	secret := r.secret("GOPURA_DATABASE_PASSWORD")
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

func TestLoadMigrateRefuses(t *testing.T) {
	password := "GOPURA_DATABASE_PASSWORD_FILE=" + writeFile(t, "hunter2")
	tests := map[string]struct {
		url  string
		want string
	}{
		"password in the address":  {"postgres://gopura:hunter3@db/gopura?sslmode=disable", "GOPURA_DATABASE_PASSWORD_FILE"},
		"password as an option":    {"postgres://gopura@db/gopura?sslmode=disable&password=hunter3", "password"},
		"broken address":           {"postgres://gopura:hunter3@db:x/gopura?sslmode=disable", "GOPURA_DATABASE_URL"},
		"other scheme":             {"mysql://gopura@db/gopura?sslmode=disable", "postgres://"},
		"no user":                  {"postgres://db/gopura?sslmode=disable", "user"},
		"no host":                  {"postgres://gopura@/gopura?sslmode=disable", "host"},
		"no database":              {"postgres://gopura@db?sslmode=disable", "database"},
		"no encryption mode":       {"postgres://gopura@db/gopura", "sslmode"},
		"optional encryption":      {"postgres://gopura@db/gopura?sslmode=prefer", "sslmode"},
		"encryption without name":  {"postgres://gopura@db/gopura?sslmode=verify-ca", "sslmode"},
		"encryption without check": {"postgres://gopura@db/gopura?sslmode=require", "sslmode"},
		"mode given twice":         {"postgres://gopura@db/gopura?sslmode=verify-full&sslmode=disable", "sslmode"},
		"unknown option":           {"postgres://gopura@db/gopura?sslmode=disable&host=other", "host"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := LoadMigrate([]string{"GOPURA_DATABASE_URL=" + test.url, password})
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %q, want it to contain %q", err, test.want)
			}
			if strings.Contains(err.Error(), "hunter") {
				t.Errorf("error %q contains a password", err)
			}
		})
	}
}

func TestEveryCommandNeedsTheDatabase(t *testing.T) {
	_, serveErr := Load(nil)
	_, migrateErr := LoadMigrate(nil)
	for command, err := range map[string]error{"serve": serveErr, "migrate": migrateErr} {
		if err == nil {
			t.Fatalf("%s: no error", command)
		}
		for _, name := range []string{"GOPURA_DATABASE_URL", "GOPURA_DATABASE_PASSWORD_FILE"} {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("%s: error = %q, want it to name %s", command, err, name)
			}
		}
	}
}

func TestLoadMigrate(t *testing.T) {
	for _, url := range []string{
		"postgres://gopura@db/gopura?sslmode=disable",
		"postgres://gopura@db.example.com:5433/gopura?sslmode=verify-full&sslrootcert=/ca.pem",
	} {
		// Settings of other commands are not a mistake.
		got, err := LoadMigrate([]string{
			"GOPURA_DATABASE_URL=" + url, "GOPURA_DATABASE_PASSWORD_FILE=" + writeFile(t, "hunter2\n"), "GOPURA_LISTEN=:80",
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Database.URL != url || got.Database.Password.Reveal() != "hunter2" || got.LogLevel != slog.LevelInfo {
			t.Errorf("LoadMigrate() = %+v", got)
		}
	}
}

func TestEveryCommandRefusesASecretInTheEnvironment(t *testing.T) {
	_, err := Load([]string{"GOPURA_DATABASE_PASSWORD=hunter2"})
	if err == nil || !strings.Contains(err.Error(), "GOPURA_DATABASE_PASSWORD_FILE") {
		t.Fatalf("error = %v, want it to name GOPURA_DATABASE_PASSWORD_FILE", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error %q contains the secret", err)
	}
}

func TestLoadMigrateRefusesVariablesOfTheDriver(t *testing.T) {
	_, err := LoadMigrate([]string{
		"GOPURA_DATABASE_URL=postgres://gopura@db/gopura?sslmode=disable",
		"GOPURA_DATABASE_PASSWORD_FILE=" + writeFile(t, "hunter2"),
		"PGPORT=5433",
	})
	if err == nil || !strings.Contains(err.Error(), "PGPORT") {
		t.Errorf("error = %v, want it to name PGPORT", err)
	}
}

func TestLoadHealthRefuses(t *testing.T) {
	tests := map[string]struct{ variable, want string }{
		"a free port":        {"GOPURA_INTERNAL_LISTEN=127.0.0.1:0", "GOPURA_INTERNAL_LISTEN"},
		"no port":            {"GOPURA_INTERNAL_LISTEN=127.0.0.1", "GOPURA_INTERNAL_LISTEN"},
		"an unknown setting": {"GOPURA_INTERNAL_LISTENS=127.0.0.1:1", "unknown setting"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadHealth([]string{test.variable}); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestLoadHealthNeedsNoDatabase(t *testing.T) {
	for want, environ := range map[string][]string{
		"127.0.0.1:8081": nil,
		":9000":          {"GOPURA_INTERNAL_LISTEN=:9000"},
	} {
		c, err := LoadHealth(environ)
		if err != nil || c.InternalListen != want {
			t.Errorf("LoadHealth(%q) = %+v, %v, want %s", environ, c, err, want)
		}
	}
}

func TestLoadReadsTheMailServer(t *testing.T) {
	const from = "GOPURA_MAIL_FROM=gopura@example.org"
	for name, test := range map[string]struct {
		environ []string
		want    Mail
	}{
		"none": {nil, Mail{}},
		// Every installation has the file.
		"only the password": {[]string{"GOPURA_MAIL_PASSWORD_FILE=/run/mail"}, Mail{}},
		"smallest":          {[]string{"GOPURA_MAIL_HOST=mail.example.org", from}, Mail{"mail.example.org", 587, "starttls", "", "", "gopura@example.org"}},
		"tls": {
			[]string{"GOPURA_MAIL_HOST=192.0.2.1", "GOPURA_MAIL_ENCRYPTION=tls", "GOPURA_MAIL_USER=me@example.org", "GOPURA_MAIL_PASSWORD_FILE=/run/mail", from},
			Mail{"192.0.2.1", 465, "tls", "me@example.org", "/run/mail", "gopura@example.org"},
		},
		"no encryption": {[]string{"GOPURA_MAIL_HOST=mail", "GOPURA_MAIL_ENCRYPTION=none", from}, Mail{"mail", 25, "none", "", "", "gopura@example.org"}},
		"own port":      {[]string{"GOPURA_MAIL_HOST=mail", "GOPURA_MAIL_PORT=2525", from}, Mail{"mail", 2525, "starttls", "", "", "gopura@example.org"}},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Load(withEverything(t, test.environ...))
			if err != nil {
				t.Fatal(err)
			}
			if c.Mail != test.want {
				t.Errorf("mail = %+v, want %+v", c.Mail, test.want)
			}
		})
	}
}

func TestLoadRefusesAWrongMailServer(t *testing.T) {
	const host, from = "GOPURA_MAIL_HOST=mail.example.org", "GOPURA_MAIL_FROM=gopura@example.org"
	for name, test := range map[string]struct {
		environ []string
		want    string
	}{
		"password in the clear": {[]string{host, from, "GOPURA_MAIL_USER=me", "GOPURA_MAIL_ENCRYPTION=none"}, "GOPURA_MAIL_USER: the password"},
		"no sender":             {[]string{host}, "GOPURA_MAIL_FROM: not set"},
		"sender with a name":    {[]string{host, "GOPURA_MAIL_FROM=Gopura <gopura@example.org>"}, "GOPURA_MAIL_FROM"},
		"sender without a host": {[]string{host, "GOPURA_MAIL_FROM=gopura"}, "GOPURA_MAIL_FROM"},
		"address, not a name":   {[]string{"GOPURA_MAIL_HOST=smtp://mail.example.org", from}, "GOPURA_MAIL_HOST"},
		"port in the name":      {[]string{"GOPURA_MAIL_HOST=mail.example.org:25", from}, "GOPURA_MAIL_HOST"},
		"port zero":             {[]string{host, from, "GOPURA_MAIL_PORT=0"}, "GOPURA_MAIL_PORT"},
		"port too high":         {[]string{host, from, "GOPURA_MAIL_PORT=65536"}, "GOPURA_MAIL_PORT"},
		"unknown encryption":    {[]string{host, from, "GOPURA_MAIL_ENCRYPTION=ssl"}, "GOPURA_MAIL_ENCRYPTION"},
		"forgotten host":        {[]string{from}, "GOPURA_MAIL_FROM: useless without GOPURA_MAIL_HOST"},
		"password":              {[]string{host, from, "GOPURA_MAIL_PASSWORD=x"}, "GOPURA_MAIL_PASSWORD: secrets are read from files only"},
		"user, no password":     {[]string{host, from, "GOPURA_MAIL_USER=me"}, "GOPURA_MAIL_PASSWORD_FILE: not set"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(withEverything(t, test.environ...))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestLoadRefusesTheAddressOfThePortal(t *testing.T) {
	for name, address := range map[string]string{ //nolint:gosec // Not a password of anything.
		"no TLS": "http://gopura.example.org", "another host": "http://localhost.example.org", "other scheme": "ftp://localhost",
		"no scheme": "gopura.example.org", "no host": "https://", "empty port": "https://gopura.example.org:",
		"slash": "https://gopura.example.org/", "path": "https://gopura.example.org/portal", "query": "https://gopura.example.org?hunter4",
		"fragment": "https://gopura.example.org#a", "password": "https://me:hunter4@gopura.example.org",
		"large letters": "https://Gopura.example.org", "usual port": "https://gopura.example.org:443",
		"other letters": "https://münchen.example", "zero first": "https://gopura.example.org:0443", "port 0": "https://gopura.example.org:0",
		"large port": "https://gopura.example.org:65536", "star": "https://*.example.org", "two dots": "https://a..b",
	} {
		t.Run(name, func(t *testing.T) {
			environ := withEverything(t)
			for i, variable := range environ {
				if strings.HasPrefix(variable, "GOPURA_URL=") {
					environ[i] = "GOPURA_URL=" + address
				}
			}
			_, err := Load(environ)
			if err == nil || !strings.Contains(err.Error(), "GOPURA_URL") {
				t.Fatalf("error = %v, want it to name GOPURA_URL", err)
			}
			if strings.Contains(err.Error(), "hunter4") {
				t.Errorf("error %q contains a password", err)
			}
		})
	}
}

func TestLoadReadsTheAddressOfThePortal(t *testing.T) {
	for _, address := range []string{portalURL, "https://gopura.example.org:8443", "https://xn--mnchen-3ya.example:65535", "http://localhost:8000"} {
		cfg, err := Load(append(withDatabase(t), "GOPURA_URL="+address, "GOPURA_KEYCLOAK_URL="+keycloakURL,
			"GOPURA_KEY_FILE="+writeFile(t, installation), "GOPURA_KEYCLOAK_SETUP_SECRET_FILE="+writeFile(t, "x")))
		if err != nil || cfg.URL != address {
			t.Errorf("URL = %q, %v, want %q", cfg.URL, err, address)
		}
	}
}

func TestLoadNeedsTheAddressOfThePortal(t *testing.T) {
	environ := slices.DeleteFunc(withEverything(t), func(variable string) bool { return strings.HasPrefix(variable, "GOPURA_URL=") })
	if _, err := Load(environ); err == nil || !strings.Contains(err.Error(), "GOPURA_URL: not set") {
		t.Errorf("error = %v, want it to name GOPURA_URL", err)
	}
}

// The languages that are translated are those that can be chosen.
func TestTheLanguagesAreThoseOfTheTexts(t *testing.T) {
	folders, err := os.ReadDir("../../locales")
	if err != nil {
		t.Fatal(err)
	}
	var languages []string
	for _, folder := range folders {
		if folder.IsDir() {
			languages = append(languages, folder.Name())
		}
	}
	if !slices.Equal(languages, Languages) {
		t.Errorf("Languages = %q, but the texts are in %q", Languages, languages)
	}
}

func administrator(t *testing.T, changed, to string) []string {
	t.Helper()
	values := map[string]string{"USERNAME": "jane", "EMAIL": "jane@example.org", "GIVEN_NAME": "Jane", "FAMILY_NAME": "Doe Smith"}
	if changed != "" {
		values[changed] = to
	}
	environ := []string{"GOPURA_ADMINISTRATOR_PASSWORD_FILE=" + writeFile(t, "hunter5")}
	for name, value := range values {
		if value != "missing" {
			environ = append(environ, "GOPURA_ADMINISTRATOR_"+name+"="+value)
		}
	}
	return withEverything(t, environ...)
}

func TestLoadRefusesHalfAnAdministrator(t *testing.T) {
	for _, test := range [][2]string{
		{"USERNAME", "missing"},
		{"EMAIL", "missing"},
		{"GIVEN_NAME", "missing"},
		{"FAMILY_NAME", "missing"},
		{"USERNAME", ""},
		{"USERNAME", "Hunter6"},
		{"USERNAME", "hunter6@x"},
		{"USERNAME", "x6"},
		{"EMAIL", "hunter6"},
		{"EMAIL", "Hunter6 <a@example.org>"},
	} {
		_, err := Load(administrator(t, test[0], test[1]))
		if err == nil || !strings.Contains(err.Error(), "GOPURA_ADMINISTRATOR_"+test[0]) {
			t.Errorf("%q: error = %v, want it to name the setting", test, err)
		} else if strings.Contains(strings.ToLower(err.Error()), "hunter6") {
			t.Errorf("%q: error %q contains personal data", test, err)
		}
	}
}

func TestLoadReadsTheAdministrator(t *testing.T) {
	got, err := Load(administrator(t, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	a := got.Administrator
	if a.Username != "jane" || a.Email != "jane@example.org" || a.GivenName != "Jane" || a.FamilyName != "Doe Smith" || a.Password.Reveal() != "hunter5" {
		t.Errorf("administrator = %+v", a)
	}
}

// Every installation has the file, and an empty one must not stop the portal.
func TestThePasswordAloneMakesNoAdministrator(t *testing.T) {
	got, err := Load(withEverything(t, "GOPURA_ADMINISTRATOR_PASSWORD_FILE="+writeFile(t, "")))
	if err != nil || got.Administrator != (Administrator{}) {
		t.Errorf("Load() = %+v, %v", got.Administrator, err)
	}
}
