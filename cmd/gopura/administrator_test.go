package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

type fakePeople struct {
	had, exists      bool
	asked            int
	made             []store.Person
	dbErr, engineErr error
}

func (f *fakePeople) HadAdministrator(context.Context) (bool, error) { return f.had, nil }

func (f *fakePeople) AddFirstAdministrator(_ context.Context, person store.Person, _ time.Time) (bool, error) {
	if f.dbErr != nil {
		return false, f.dbErr
	}
	f.made = append(f.made, person)
	return true, nil
}

func (f *fakePeople) AddPerson(context.Context, keycloak.NewPerson) (string, bool, error) {
	f.asked++
	return "engine-jane", !f.exists, f.engineErr
}

var first = config.Administrator{
	Username: "jane", Email: "jane@example.org", GivenName: "Jane", FamilyName: "Doe", Password: config.NewSecret("hunter2"),
}

func ensureWith(f *fakePeople, wanted config.Administrator) (string, error) {
	var log bytes.Buffer
	err := ensureAdministrator(context.Background(), wanted, f, f, slog.New(slog.NewTextHandler(&log, nil)))
	return log.String(), err
}

func TestTheSettingsMakeNoSecondAdministrator(t *testing.T) {
	f := &fakePeople{had: true}
	if _, err := ensureWith(f, first); err != nil || f.asked != 0 || len(f.made) != 0 {
		t.Errorf("error %v, asked the engine %d times, made %v", err, f.asked, f.made)
	}
}

func TestAnInstallationWithoutAnAdministratorSaysSo(t *testing.T) {
	f := &fakePeople{}
	log, err := ensureWith(f, config.Administrator{})
	if err != nil || f.asked != 0 || !strings.Contains(log, "level=WARN") || !strings.Contains(log, "no administrator") {
		t.Errorf("error %v, asked %d times, log %q", err, f.asked, log)
	}
}

func TestTheFirstAdministratorIsMade(t *testing.T) {
	for _, exists := range []bool{false, true} {
		f := &fakePeople{exists: exists}
		log, err := ensureWith(f, first)
		if err != nil {
			t.Fatal(err)
		}
		want := store.Person{KeycloakUserID: "engine-jane", Username: "jane", Email: "jane@example.org", DisplayName: "Jane Doe"}
		if len(f.made) != 1 || f.made[0] != want {
			t.Errorf("made %+v, want %+v", f.made, want)
		}
		if strings.Contains(log, "its password stays") != exists {
			t.Errorf("the account existed: %v, log %q", exists, log)
		}
		for _, private := range []string{"jane", "Jane", "Doe", "hunter2"} {
			if strings.Contains(log, private) {
				t.Errorf("log %q contains %q", log, private)
			}
		}
	}
}

// The caller repeats a step that failed.
func TestAFailureIsReported(t *testing.T) {
	problem := errors.New("down")
	if _, err := ensureWith(&fakePeople{engineErr: problem}, first); !errors.Is(err, problem) {
		t.Errorf("the engine is down: %v", err)
	}
	if _, err := ensureWith(&fakePeople{dbErr: problem}, first); !errors.Is(err, problem) {
		t.Errorf("the database is down: %v", err)
	}
}
