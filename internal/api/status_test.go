package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/health"
	"github.com/aafeher/gopura/internal/store"
)

type sick struct{ asked int }

func (s *sick) Ping(context.Context) error                 { return s.Check(context.Background()) }
func (s *sick) Queue(context.Context) (store.Queue, error) { return store.Queue{}, nil }
func (s *sick) Check(context.Context) error {
	s.asked++
	return errors.New("dial mail.internal.example.org as gopura@example.org")
}

func TestOnlyAdministratorsSeeTheStatus(t *testing.T) {
	mail := &sick{}
	status := NewStatus(health.Checker{Database: &sick{}, Engine: &sick{}, Mail: mail, Now: time.Now})
	ask := func(current *session) (int, string) {
		s := newServer(slog.New(slog.DiscardHandler), func(*http.Request) (*session, error) { return current, nil })
		s.status = status
		s.registerStatus()
		answer := call(t, s.handler(), http.MethodGet, "/api/v1/status", "")
		return answer.Code, answer.Body.String()
	}
	for want, current := range map[int]*session{http.StatusUnauthorized: nil, http.StatusForbidden: {personID: "1"}} {
		if code, said := ask(current); code != want || strings.Contains(said, "checks") {
			t.Errorf("status = %d, want %d: %s", code, want, said)
		}
	}
	if mail.asked != 0 {
		t.Error("the checks ran for somebody who may not see them")
	}
	code, said := ask(&session{personID: "1", administrator: true})
	var report StatusReport
	if err := json.Unmarshal([]byte(said), &report); err != nil || code != http.StatusOK || len(report.Checks) != 3 {
		t.Fatalf("an administrator: %d, %v, %s", code, err, said)
	}
	if got := report.Checks[2]; got.Check != "mail" || got.Code != "mail.failed" || got.State != "problem" {
		t.Errorf("the mail server: %+v", got)
	}
	// The reason is for whoever runs the server.
	if strings.Contains(said, "example.org") {
		t.Errorf("the answer names an address: %s", said)
	}
	if ask(&session{personID: "1", administrator: true}); mail.asked != 1 {
		t.Errorf("asked the mail server %d times within a few seconds", mail.asked)
	}
}
