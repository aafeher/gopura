package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/api"
	"github.com/aafeher/gopura/internal/health"
	"github.com/aafeher/gopura/internal/store/storetest"
	"github.com/aafeher/gopura/locales"
)

func TestTheDoctorNamesEveryProblem(t *testing.T) {
	db, environ := installed(t)
	owner := storetest.Connect(t, db.Owner)
	status := t.TempDir()
	examine := func(environ ...string) (int, string) {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), []string{"doctor"}, environ, nil, &stdout, &stderr)
		return code, stdout.String() + stderr.String()
	}
	expect := func(when string, code int, said string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if code != 1 || !strings.Contains(said, part) {
				t.Errorf("%s: %d, no %q in\n%s", when, code, part, said)
			}
		}
	}
	if _, err := owner.Exec(t.Context(), `insert into river_job (kind, args, state, max_attempts, attempt, errors, created_at, finalized_at) values
		('account', '{}', 'retryable', 9, 5, array_fill('{}'::jsonb, array[5]), now() - interval '1 hour', null),
		('account', '{}', 'retryable', 9, 5, array_fill('{}'::jsonb, array[5]), now(), null),
		('account', '{}', 'running', 9, 5, array_fill('{}'::jsonb, array[4]), now() - interval '1 hour', null),
		('checkpoint', '{}', 'completed', 5, 1, null, now(), now() - interval '2 hours'),
		('checkpoint', '{}', 'cancelled', 5, 1, null, now(), now() - interval '1 hour'),
		('checkpoint', '{}', 'discarded', 5, 5, null, now(), now())`); err != nil {
		t.Fatal(err)
	}
	code, said := examine(append(environ, "GOPURA_STATUS_FOLDER="+status)...)
	expect("a new installation", code, said, "ok       Database: ", "problem  Background work: Jobs that have failed five times or more, for more than ten minutes: 1.",
		"problem  Log of what happened: Somebody has changed the log", "problem  Sign-in: ", "Reason: reach the sign-in engine", "What helps: ",
		"ok       E-mail: There is no mail server", "problem  Backup: The portal knows of no backup")

	if _, err := owner.Exec(t.Context(), "update river_job set state = 'completed', finalized_at = now()"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(status, "backup"), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, said = examine(append(environ, "GOPURA_STATUS_FOLDER="+status)...)
	expect("later", code, said, "Jobs that wait: 0", "ok       Log of what happened: ", "ok       Backup: ")

	if _, err := owner.Exec(t.Context(), "delete from goose_db_version where version_id > 1"); err != nil {
		t.Fatal(err)
	}
	code, said = examine(environ...)
	expect("a database that is too old", code, said, "problem  Database: ", "it has version 1")
	if strings.Contains(said, "Background work") {
		t.Errorf("without a database nothing is known about jobs:\n%s", said)
	}
	code, said = examine(append(environ, "GOPURA_LANGUAGE=xx")...)
	expect("wrong settings", code, said, "GOPURA_LANGUAGE")
}

func TestOnlyProblemsCount(t *testing.T) {
	end := time.Date(2027, 6, 8, 10, 0, 0, 0, time.UTC)
	budapest, err := time.LoadLocation("Europe/Budapest")
	if err != nil {
		t.Fatal(err)
	}
	soon := health.Result{Check: "certificate", Code: "ends_soon", State: health.Warning, At: &end}
	var stdout bytes.Buffer
	if healthy, err := tell(&stdout, []health.Result{soon}, budapest); err != nil || !healthy || !strings.Contains(stdout.String(), "warning  Certificate: The certificate ends soon: 2027-06-08 12:00 CEST") {
		t.Errorf("a warning: %v, %v, %s", healthy, err, stdout.String())
	}
	bad := health.Result{Check: "mail", Code: "failed", State: health.Problem, Err: errors.New("no")}
	if healthy, err := tell(&stdout, []health.Result{bad, soon}, budapest); err != nil || healthy {
		t.Errorf("a problem and a warning: %v, %v", healthy, err)
	}
	if _, err := tell(&stdout, []health.Result{{Check: "mail", Code: "x"}}, budapest); err == nil {
		t.Error("a result without a text is no error")
	}
}

// The codes are written in the checks, and a missing text would be found only when something is wrong.
func TestEveryResultHasItsTexts(t *testing.T) {
	source, err := os.ReadFile("../../internal/health/health.go")
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]map[string]json.RawMessage
	if err := json.Unmarshal(locales.Health, &texts); err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`Check: "(\w+)", Code: "(\w+)"`).FindAllStringSubmatch(string(source), -1)
	for _, code := range []string{"ended", "not_yet", "ends_soon"} {
		found = append(found, []string{"", "certificate", code})
	}
	used := map[string]bool{}
	for _, result := range found {
		used[result[1]+"."+result[2]] = true
		if texts[result[1]][result[2]] == nil || texts[result[1]]["title"] == nil {
			t.Errorf("%s.%s has no text", result[1], result[2])
		}
	}
	description, err := api.Description()
	if err != nil {
		t.Fatal(err)
	}
	for name := range used {
		if !strings.Contains(string(description), "- "+name+"\n") {
			t.Errorf("the API does not know %s", name)
		}
	}
	for check, codes := range texts {
		for code := range codes {
			if code != "title" && !used[check+"."+code] {
				t.Errorf("%s.%s is not used", check, code)
			}
		}
	}
}
