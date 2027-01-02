package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/secret"
	"github.com/aafeher/gopura/internal/store"
)

const (
	// The browser accepts names with this prefix only over HTTPS, for this host alone.
	sessionCookie = "__Host-gopura-session"
	attemptCookie = "__Host-gopura-sign-in"

	// How often a session in use is renewed in the sign-in engine. The engine forgives two minutes of idle time, so
	// this must be shorter: otherwise it would end sessions that are still open here.
	renewalPause = time.Minute
	// A person waits for these requests.
	engineTimeout = 5 * time.Second
	// The time for the sign-in page, a forgotten password included.
	attemptLifetime = time.Hour
	// How long ended sessions are kept.
	keepSessions  = 30 * 24 * time.Hour
	cleaningPause = time.Hour
)

// Engine is what the API needs from the sign-in engine.
type Engine interface {
	BeginSignIn(ctx context.Context, language string, task keycloak.Task, again bool) (string, keycloak.Attempt, error)
	FinishSignIn(ctx context.Context, answer keycloak.Answer, attempt keycloak.Attempt) (keycloak.SignedIn, error)
	RenewSession(ctx context.Context, refreshToken string) (string, error)
	EndSession(ctx context.Context, refreshToken string) error
	EndedSession(ctx context.Context, message string) (string, error)
}

// Sessions knows who is signed in to the portal.
type Sessions struct {
	logger *slog.Logger
	store  *store.Store
	engine Engine
	box    *secret.Box
	now    func() time.Time
}

// NewSessions returns the sessions in the database.
func NewSessions(logger *slog.Logger, db *store.Store, engine Engine, box *secret.Box) *Sessions {
	return &Sessions{logger: logger, store: db, engine: engine, box: box, now: time.Now}
}

func hashOf(id string) store.TokenHash { return sha256.Sum256([]byte(id)) }

func tokensOf(hash store.TokenHash) secret.Place {
	return secret.Place{Table: "session", Row: hex.EncodeToString(hash[:]), Column: "tokens_encrypted"}
}

// find returns the open session with this ID, or nil. A session in use is also renewed in the sign-in engine.
func (s *Sessions) find(ctx context.Context, id string) (*session, error) {
	if id == "" {
		return nil, nil
	}
	hash, now := hashOf(id), s.now()
	open, err := s.store.OpenSession(ctx, hash, now, keycloak.SessionIdle)
	if errors.Is(err, store.ErrNoSession) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	first, err := s.store.TouchSession(ctx, hash, now, renewalPause)
	if err != nil {
		return nil, err
	}
	if first {
		// To the end, even if the browser no longer waits.
		over, err := s.renew(context.WithoutCancel(ctx), hash, open.TokensEncrypted)
		if err != nil || over {
			return nil, err
		}
	}
	return &session{
		hash: hash, personID: open.PersonID, displayName: open.DisplayName, administrator: open.Administrator, auditor: open.Auditor, signedInAt: open.SignedInAt, tokens: open.TokensEncrypted,
		settings: store.Settings{Locale: open.Locale, Theme: open.Theme},
	}, nil
}

// renew asks the sign-in engine whether the session still exists there. If the engine says no, the session is over here
// too. If it says nothing, the session goes on: a failure of the engine must not sign everybody out.
func (s *Sessions) renew(ctx context.Context, hash store.TokenHash, encrypted []byte) (over bool, err error) {
	token, err := s.box.Open(encrypted, tokensOf(hash))
	if err != nil {
		s.logger.Warn("a session cannot be read, probably after a change of the key. It has ended.")
		return true, s.store.EndSession(ctx, hash, s.now())
	}
	waiting, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	next, err := s.engine.RenewSession(waiting, string(token))
	if errors.Is(err, keycloak.ErrSessionOver) {
		return true, s.store.EndSession(ctx, hash, s.now())
	}
	if err != nil {
		s.logger.Warn("the sign-in engine did not renew a session, it goes on", "error", err)
		return false, nil
	}
	return false, s.store.SaveTokens(ctx, hash, s.box.Seal([]byte(next), tokensOf(hash)))
}

// start begins a session and returns its cookie.
func (s *Sessions) start(ctx context.Context, person keycloak.SignedIn) (http.Cookie, error) {
	content := make([]byte, 32)
	_, _ = rand.Read(content) // It never fails.
	id := base64.RawURLEncoding.EncodeToString(content)
	hash := hashOf(id)
	err := s.store.StartSession(ctx, store.Person{
		KeycloakUserID: person.UserID, Username: person.Username, Email: person.Email, DisplayName: person.DisplayName,
		GivenName: person.GivenName, FamilyName: person.FamilyName,
	}, store.NewSession{
		Hash: hash, KeycloakSessionID: person.SessionID, TokensEncrypted: s.box.Seal([]byte(person.RefreshToken.Reveal()), tokensOf(hash)),
		SignedInAt: person.At, ExpiresAt: person.At.Add(keycloak.SessionLifetime),
	}, s.now())
	// Without a lifetime: it goes when the browser closes.
	return cookie(sessionCookie, id, 0), err
}

// end ends a session here and in the sign-in engine. It returns false if the engine did not answer, so that its session
// is still open.
func (s *Sessions) end(ctx context.Context, current *session) (bool, error) {
	ctx = context.WithoutCancel(ctx)
	// First here, because this one always works.
	if err := s.store.EndSession(ctx, current.hash, s.now()); err != nil {
		return false, err
	}
	token, err := s.box.Open(current.tokens, tokensOf(current.hash))
	if err == nil {
		waiting, cancel := context.WithTimeout(ctx, engineTimeout)
		defer cancel()
		err = s.engine.EndSession(waiting, string(token))
	}
	if err != nil {
		s.logger.Warn("a person signed out, but the session in the sign-in engine is still open", "error", err)
		return false, nil
	}
	return true, nil
}

// Clean ends and deletes old sessions, now and every hour, until the context ends.
func (s *Sessions) Clean(ctx context.Context) {
	for {
		ended, deleted, err := s.store.CleanSessions(ctx, s.now(), keycloak.SessionIdle, keepSessions)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			s.logger.Error("clean the sessions", "error", err)
		case ended+deleted > 0:
			s.logger.Info("cleaned the sessions", "ended", ended, "deleted", deleted)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(cleaningPause):
		}
	}
}

var attemptPlace = secret.Place{Table: "cookie", Column: attemptCookie}

type attempt struct {
	keycloak.Attempt
	Language string
	Until    time.Time
}

// remember returns the cookie that brings a sign-in back. It is encrypted, so the browser cannot make one.
func (s *Sessions) remember(begun keycloak.Attempt, language string) (http.Cookie, error) {
	content, err := json.Marshal(attempt{Attempt: begun, Language: language, Until: s.now().Add(attemptLifetime)})
	if err != nil {
		return http.Cookie{}, fmt.Errorf("remember the sign-in: %w", err)
	}
	return cookie(attemptCookie, base64.RawURLEncoding.EncodeToString(s.box.Seal(content, attemptPlace)), attemptLifetime), nil
}

// recall reads that cookie. Without a valid one the attempt is empty, and matches no answer.
func (s *Sessions) recall(value string) attempt {
	sealed, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return attempt{}
	}
	content, err := s.box.Open(sealed, attemptPlace)
	if err != nil {
		return attempt{}
	}
	var a attempt
	if json.Unmarshal(content, &a) != nil || !s.now().Before(a.Until) {
		return attempt{}
	}
	return a
}

// cookie makes a cookie that no script can read. Without a lifetime it lasts until the browser closes.
func cookie(name, value string, lifetime time.Duration) http.Cookie {
	return http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: int(lifetime.Seconds()),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

// without makes the browser forget a cookie.
func without(name string) http.Cookie { return cookie(name, "", -time.Second) }
