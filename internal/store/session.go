package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/generated"
)

// ErrNoSession means that there is no such session, or that it is over.
var ErrNoSession = errors.New("no open session")

// TokenHash is the SHA-256 of the ID in the cookie. It has a type of its own so that nobody stores the ID itself.
type TokenHash [32]byte

// Person is what the sign-in engine says about somebody who signs in.
type Person struct {
	// KeycloakUserID never changes, the names can.
	KeycloakUserID string
	Username       string
	// Email is empty if the person has none.
	Email string
	// DisplayName may be empty. The user name takes its place.
	DisplayName string
	// GivenName and FamilyName may be empty too.
	GivenName, FamilyName string
}

// NewSession is a session that begins.
type NewSession struct {
	Hash              TokenHash
	KeycloakSessionID string
	TokensEncrypted   []byte
	SignedInAt        time.Time
	ExpiresAt         time.Time
}

// Session is an open session.
type Session struct {
	PersonID        string
	DisplayName     string
	Administrator   bool
	Auditor         bool
	Locale, Theme   *string // Nil as long as the person has not chosen.
	TokensEncrypted []byte
	SignedInAt      time.Time
	LastSeenAt      time.Time
	ExpiresAt       time.Time
}

// StartSession saves the person and begins a session, both or nothing.
func (s *Store) StartSession(ctx context.Context, person Person, session NewSession, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		id, err := savePerson(ctx, queries, person, now)
		if err != nil {
			return err
		}
		return queries.AddSession(ctx, generated.AddSessionParams{
			TokenHash: session.Hash[:], PersonID: id, KeycloakSessionID: session.KeycloakSessionID,
			TokensEncrypted: session.TokensEncrypted, SignedInAt: session.SignedInAt, Now: now, ExpiresAt: session.ExpiresAt,
		})
	})
	if err != nil {
		return fmt.Errorf("start a session: %w", err)
	}
	return nil
}

func savePerson(ctx context.Context, queries *generated.Queries, person Person, now time.Time) (string, error) {
	email := known(person.Email)
	if err := queries.AdoptAccount(ctx, generated.AdoptAccountParams{
		KeycloakUserID: person.KeycloakUserID, Username: person.Username, Email: email, Now: now,
	}); err != nil {
		return "", err
	}
	id, err := queries.SavePerson(ctx, generated.SavePersonParams{
		KeycloakUserID: person.KeycloakUserID, Username: person.Username, Email: email,
		DisplayName: cmp.Or(person.DisplayName, person.Username), GivenName: known(person.GivenName), FamilyName: known(person.FamilyName), Now: now,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		left, err := queries.HasLeft(ctx, person.KeycloakUserID)
		switch {
		case err != nil:
			return "", err
		case left:
			return "", ErrLeft
		}
		return "", ErrOtherAddress
	}
	return id, err
}

// known returns nil for an empty text.
func known(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// OpenSession returns a session that is not over and was used within the idle time. Otherwise the error is ErrNoSession.
func (s *Store) OpenSession(ctx context.Context, hash TokenHash, now time.Time, idle time.Duration) (Session, error) {
	row, err := s.queries.OpenSession(ctx, generated.OpenSessionParams{TokenHash: hash[:], Now: now, IdleSince: now.Add(-idle)})
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, fmt.Errorf("read a session: %w", err)
	}
	return Session(row), nil
}

// TouchSession notes that a session was used, unless that was noted within the pause already. Then it returns false. Of
// several requests at the same moment only one gets true.
func (s *Store) TouchSession(ctx context.Context, hash TokenHash, now time.Time, pause time.Duration) (bool, error) {
	changed, err := s.queries.TouchSession(ctx, generated.TouchSessionParams{TokenHash: hash[:], Now: now, SeenBefore: now.Add(-pause)})
	if err != nil {
		return false, fmt.Errorf("note the use of a session: %w", err)
	}
	return changed > 0, nil
}

// SaveTokens replaces the tokens of a session. An ended one gets none.
func (s *Store) SaveTokens(ctx context.Context, hash TokenHash, encrypted []byte) error {
	if err := s.queries.RenewSession(ctx, generated.RenewSessionParams{TokenHash: hash[:], TokensEncrypted: encrypted}); err != nil {
		return fmt.Errorf("save the tokens of a session: %w", err)
	}
	return nil
}

// CleanSessions ends the sessions that nobody can use any more, and deletes those that ended before the time to keep.
func (s *Store) CleanSessions(ctx context.Context, now time.Time, idle, keep time.Duration) (ended, deleted int64, err error) {
	ended, err = s.queries.EndOldSessions(ctx, generated.EndOldSessionsParams{Now: now, IdleSince: now.Add(-idle)})
	if err != nil {
		return 0, 0, fmt.Errorf("end old sessions: %w", err)
	}
	deleted, err = s.queries.DeleteOldSessions(ctx, now.Add(-keep))
	if err != nil {
		return ended, 0, fmt.Errorf("delete old sessions: %w", err)
	}
	return ended, deleted, nil
}

// EndSession ends a session and forgets its tokens. It can be repeated.
func (s *Store) EndSession(ctx context.Context, hash TokenHash, now time.Time) error {
	if err := s.queries.EndSession(ctx, generated.EndSessionParams{TokenHash: hash[:], Now: now}); err != nil {
		return fmt.Errorf("end a session: %w", err)
	}
	return nil
}

// EndSessionsOfEngine ends every session that began in this session of the sign-in engine. It can be repeated.
func (s *Store) EndSessionsOfEngine(ctx context.Context, keycloakSessionID string, now time.Time) error {
	err := s.queries.EndSessionsOfEngine(ctx, generated.EndSessionsOfEngineParams{KeycloakSessionID: keycloakSessionID, Now: now})
	if err != nil {
		return fmt.Errorf("end the sessions of the sign-in engine: %w", err)
	}
	return nil
}
