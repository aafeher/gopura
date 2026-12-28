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
	failedPage = "/sign-in-failed"
)

// The reasons on the page for a failed sign-in.
const (
	reasonExpired     = "expired"
	reasonFailed      = "failed"
	reasonUnavailable = "unavailable"
)

type redirect struct {
	Location  string        `header:"Location"`
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

// answerInput takes the parameters of the engine. The others are ignored, because a new release can add some.
type answerInput struct {
	State   string `query:"state"`
	Code    string `query:"code"`
	Issuer  string `query:"iss"`
	Error   string `query:"error"`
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
		path:       "/sign-in",
		summary:    "Go to the sign-in page",
		permission: permissionPublic,
		status:     http.StatusSeeOther,
	}, s.beginSignIn)
	register(s, operation{
		id:         "finish-sign-in",
		method:     http.MethodGet,
		path:       "/sign-in/callback",
		summary:    "Come back from the sign-in page",
		permission: permissionPublic,
		status:     http.StatusSeeOther,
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

func failedSignIn(reason string) *redirect {
	return &redirect{Location: failedPage + "?reason=" + reason}
}

func (s *server) beginSignIn(ctx context.Context, _ *struct{}) (*redirect, error) {
	ctx, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	address, begun, err := s.sessions.engine.BeginSignIn(ctx)
	if err != nil {
		s.logger.Warn("nobody can sign in", "error", err)
		return failedSignIn(reasonUnavailable), nil
	}
	remembered, err := s.sessions.remember(begun)
	if err != nil {
		return nil, err
	}
	return &redirect{Location: address, SetCookie: []http.Cookie{remembered}}, nil
}

func (s *server) finishSignIn(ctx context.Context, input *answerInput) (*redirect, error) {
	waiting, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	person, err := s.sessions.engine.FinishSignIn(waiting, keycloak.Answer{
		State: input.State, Code: input.Code, Issuer: input.Issuer, Error: input.Error,
	}, s.sessions.recall(input.Attempt))
	if errors.Is(err, keycloak.ErrStaleAnswer) {
		// The same answer twice, for example with the back button. Or another tab has begun a sign-in since then: it can
		// still finish.
		current, err := s.sessions.find(ctx, input.Session)
		if err != nil {
			return nil, err
		}
		if current != nil {
			return &redirect{Location: homePage}, nil
		}
		return failedSignIn(reasonExpired), nil
	}
	if err != nil {
		s.logger.Warn("a sign-in failed", "error", err)
		return failedSignIn(reasonFailed), nil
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
	return &redirect{Location: homePage, SetCookie: []http.Cookie{without(attemptCookie), started}}, nil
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
