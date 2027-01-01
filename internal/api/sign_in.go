package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/aafeher/gopura/internal/keycloak"
)

// Where the browser goes after a sign-in.
const (
	homePage   = "/"
	signInPath = "/sign-in"
	failedPage = "/sign-in-failed"
	// The part of the settings where the tasks begin.
	securityPage     = "/settings"
	securityFragment = "#security"
)

// The reasons on the page for a failed sign-in.
const (
	reasonBusy        = "busy"
	reasonExpired     = "expired"
	reasonFailed      = "failed"
	reasonUnavailable = "unavailable"
)

type redirect struct {
	Location  string        `header:"Location"`
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

type beginInput struct {
	Language string `query:"language" pattern:"^[A-Za-z0-9-]*$" maxLength:"35" doc:"Language of the sign-in page. Without it the browser decides."`
	Task     string `query:"task" enum:"password,authenticator,passkey" doc:"What to change on the way. Without it the person only signs in."`
	Again    bool   `query:"again" doc:"Ask for the password and the second factor, or the passkey, even if the person is signed in"`
}

// answerInput takes the parameters of the engine. The others are ignored, because a new release can add some.
type answerInput struct {
	State   string `query:"state"`
	Code    string `query:"code"`
	Issuer  string `query:"iss"`
	Error   string `query:"error"`
	Status  string `query:"kc_action_status"`
	Attempt string `cookie:"__Host-gopura-sign-in"`
	Session string `cookie:"__Host-gopura-session"`
}

type endedInput struct {
	RawBody []byte `contentType:"application/x-www-form-urlencoded"`
}

func (s *server) registerSignIn() {
	register(s, operation{
		id:         "begin-sign-in",
		method:     http.MethodGet,
		path:       signInPath,
		summary:    "Go to the sign-in page",
		permission: permissionPublic,
		status:     http.StatusSeeOther,
		page:       true,
	}, s.beginSignIn)
	register(s, operation{
		id:         "finish-sign-in",
		method:     http.MethodGet,
		path:       "/sign-in/callback",
		summary:    "Come back from the sign-in page",
		permission: permissionPublic,
		status:     http.StatusSeeOther,
		page:       true,
		foreign:    true,
	}, s.finishSignIn)
	register(s, operation{
		id:         "end-session-from-engine",
		method:     http.MethodPost,
		path:       "/sign-in/ended",
		summary:    "The sign-in engine says that a session has ended",
		permission: permissionPublic,
		status:     http.StatusNoContent,
	}, s.sessionEnded)
}

// failedSignIn leads to the page for a failure. Somebody with a task is signed in already, and returns to the settings.
func failedSignIn(reason string, begun keycloak.Attempt, outcome keycloak.Outcome) *redirect {
	if begun.Task != "" {
		return &redirect{Location: pageAfter(begun.Task, outcome)}
	}
	page := failedPage + "?reason=" + reason
	if begun.Again {
		page += "&again=true" // The next try has to ask for everything too.
	}
	return &redirect{Location: page}
}

func (s *server) beginSignIn(ctx context.Context, input *beginInput) (*redirect, error) {
	wanted := keycloak.Attempt{Task: keycloak.Task(input.Task), Again: input.Again}
	if busy(ctx) {
		return failedSignIn(reasonBusy, wanted, keycloak.OutcomeFailed), nil
	}
	ctx, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	address, begun, err := s.sessions.engine.BeginSignIn(ctx, input.Language, keycloak.Task(input.Task), input.Again)
	if err != nil {
		s.logger.Warn("nobody can sign in", "error", err)
		return failedSignIn(reasonUnavailable, wanted, keycloak.OutcomeFailed), nil
	}
	remembered, err := s.sessions.remember(begun, input.Language)
	if err != nil {
		return nil, err
	}
	return &redirect{Location: address, SetCookie: []http.Cookie{remembered}}, nil
}

// pageAfter says where a sign-in leads. A task leads back to where it began, which says how it ended.
func pageAfter(task keycloak.Task, outcome keycloak.Outcome) string {
	switch {
	case task == "":
		return homePage
	case outcome == keycloak.OutcomeCancelled:
		return securityPage + securityFragment
	default:
		return securityPage + "?" + url.Values{"task": {string(task)}, "outcome": {string(outcome)}}.Encode() + securityFragment
	}
}

// finishSignIn answers a person, not a script. So every failure leads to a page.
func (s *server) finishSignIn(ctx context.Context, input *answerInput) (*redirect, error) {
	if busy(ctx) {
		// The engine may have changed something already.
		return failedSignIn(reasonBusy, s.sessions.recall(input.Attempt).Attempt, keycloak.OutcomeUnknown), nil
	}
	next, err := s.signInWith(ctx, input)
	if err != nil {
		s.logger.Error("a sign-in failed", "error", err)
		return failedSignIn(reasonFailed, s.sessions.recall(input.Attempt).Attempt, keycloak.OutcomeUnknown), nil
	}
	return next, nil
}

func (s *server) signInWith(ctx context.Context, input *answerInput) (*redirect, error) {
	begun := s.sessions.recall(input.Attempt)
	waiting, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	person, err := s.sessions.engine.FinishSignIn(waiting, keycloak.Answer{
		State: input.State, Code: input.Code, Issuer: input.Issuer, Error: input.Error, TaskStatus: input.Status,
	}, begun.Attempt)
	if errors.Is(err, keycloak.ErrStaleAnswer) {
		// The same answer twice, for example with the back button.
		current, err := s.sessions.find(ctx, input.Session)
		if err != nil {
			return nil, err
		}
		// Whoever had to prove who they are again has a session all the time, and has not done it yet.
		if current != nil && !begun.Again {
			// Or of an earlier task, while the browser remembers only the last one.
			return &redirect{Location: pageAfter(begun.Task, keycloak.OutcomeUnknown)}, nil
		}
		if begun.State != "" && begun.State != input.State {
			// Another tab has begun a sign-in since then, and the browser remembers only the last one. Once more: the
			// engine knows the person by now, and asks again only if it has to.
			again := url.Values{"language": {begun.Language}}
			if begun.Task != "" {
				again.Set("task", string(begun.Task))
			}
			if begun.Again {
				again.Set("again", "true")
			}
			return &redirect{Location: basePath + signInPath + "?" + again.Encode()}, nil
		}
		return failedSignIn(reasonExpired, keycloak.Attempt{Again: begun.Again}, ""), nil
	}
	if err != nil {
		s.logger.Warn("a sign-in failed", "error", err)
		return failedSignIn(reasonFailed, begun.Attempt, keycloak.OutcomeUnknown), nil
	}
	started, err := s.sessions.start(ctx, person)
	if err != nil {
		return nil, err
	}
	// The browser forgets the earlier session, so nobody else may use it.
	if input.Session != "" {
		if err := s.sessions.store.EndSession(ctx, hashOf(input.Session), s.sessions.now()); err != nil {
			return nil, err
		}
	}
	return &redirect{Location: pageAfter(begun.Task, person.Outcome), SetCookie: []http.Cookie{without(attemptCookie), started}}, nil
}

// sessionEnded is open to everybody, but only the engine can sign the message.
func (s *server) sessionEnded(ctx context.Context, input *endedInput) (*struct{}, error) {
	form, err := url.ParseQuery(string(input.RawBody))
	if err != nil {
		return nil, fail(codeMalformed)
	}
	waiting, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	id, err := s.sessions.engine.EndedSession(waiting, form.Get("logout_token"))
	if err != nil {
		// Not louder: everybody can send something here.
		s.logger.Debug("refused a message about an ended session", "error", err)
		return nil, fail(codeMalformed)
	}
	return nil, s.sessions.store.EndSessionsOfEngine(ctx, id, s.sessions.now())
}
