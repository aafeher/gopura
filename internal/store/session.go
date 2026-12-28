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
	TokensEncrypted []byte
	SignedInAt      time.Time
	LastSeenAt      time.Time
	ExpiresAt       time.Time
}

// StartSession saves the person and begins a session, both or nothing.
func (s *Store) StartSession(ctx context.Context, person Person, session NewSession, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		var email *string
		if person.Email != "" {
			email = &person.Email
		}
		id, err := queries.SavePerson(ctx, generated.SavePersonParams{
			KeycloakUserID: person.KeycloakUserID, Username: person.Username, Email: email,
			DisplayName: cmp.Or(person.DisplayName, person.Username), Now: now,
		})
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

// TouchSession notes that a session was used.
func (s *Store) TouchSession(ctx context.Context, hash TokenHash, now time.Time) error {
	if err := s.queries.TouchSession(ctx, generated.TouchSessionParams{TokenHash: hash[:], Now: now}); err != nil {
		return fmt.Errorf("note the use of a session: %w", err)
	}
	return nil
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
