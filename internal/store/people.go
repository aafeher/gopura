package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aafeher/gopura/internal/store/generated"
)

var (
	// ErrNoPerson means that nobody has this ID.
	ErrNoPerson = errors.New("no such person")
	// ErrPersonKnown means that the portal has a person with this account already.
	ErrPersonKnown = errors.New("the person is known already")
	// ErrPersonChanged means that somebody else changed the person in the meantime, or that they signed in.
	ErrPersonChanged = errors.New("the person has changed in the meantime")
)

// StatusInvited is the status of somebody who has not signed in yet.
const StatusInvited = "invited"

// PersonEntry is a person in the list.
type PersonEntry struct {
	ID       string
	Username string
	// Email is nil if the person has none.
	Email       *string
	DisplayName string
	Status      string
	// InvitedAt is when the last invitation was sent, or nil.
	InvitedAt     *time.Time
	Administrator bool
}

// Place is a place in the list of people, right after somebody.
type Place struct {
	Name, ID string
}

// People returns the people whose names or address contain every word of the search, by name, and whether there are more.
// Without a place the list starts at the beginning.
func (s *Store) People(ctx context.Context, search string, after *Place, most int32) (people []PersonEntry, more bool, err error) {
	params := generated.PeopleParams{Words: append([]string{}, strings.Fields(search)...), Most: most + 1}
	if after != nil {
		params.AfterName, params.AfterID = after.Name, &after.ID
	}
	rows, err := s.queries.People(ctx, params)
	if err != nil {
		return nil, false, fmt.Errorf("list the people: %w", err)
	}
	if len(rows) > int(most) {
		rows, more = rows[:most], true
	}
	people = make([]PersonEntry, len(rows))
	for i, row := range rows {
		people[i] = PersonEntry(row)
	}
	return people, more, nil
}

// PersonDetail is everything that the portal knows about a person.
type PersonDetail struct {
	PersonEntry
	KeycloakUserID string
	// Nil if the person came with a sign-in and not with an invitation.
	GivenName, FamilyName *string
}

// Person returns a person, or ErrNoPerson.
func (s *Store) Person(ctx context.Context, id string) (PersonDetail, error) {
	row, err := s.queries.PersonByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return PersonDetail{}, ErrNoPerson
	}
	if err != nil {
		return PersonDetail{}, fmt.Errorf("read a person: %w", err)
	}
	return PersonDetail{
		PersonEntry: PersonEntry{
			ID: row.ID, Username: row.Username, Email: row.Email, DisplayName: row.DisplayName, Status: row.Status,
			InvitedAt: row.InvitedAt, Administrator: row.Administrator,
		},
		KeycloakUserID: row.KeycloakUserID, GivenName: row.GivenName, FamilyName: row.FamilyName,
	}, nil
}

// IsKnown says whether the portal has a person with this user name.
func (s *Store) IsKnown(ctx context.Context, username string) (bool, error) {
	known, err := s.queries.PersonIsKnown(ctx, username)
	if err != nil {
		return false, fmt.Errorf("look for a user name: %w", err)
	}
	return known, nil
}

// Invited is somebody who gets an invitation.
type Invited struct {
	KeycloakUserID, Username, Email, GivenName, FamilyName string
}

// AddInvited saves somebody who has an account, but has not signed in yet, and returns the ID. If the account belongs to
// a person already, the error is ErrPersonKnown.
func (s *Store) AddInvited(ctx context.Context, person Invited, actorID string, now time.Time) (string, error) {
	id := ""
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		var err error
		if id, err = queries.AddInvitedPerson(ctx, generated.AddInvitedPersonParams{
			KeycloakUserID: person.KeycloakUserID, Username: person.Username, Email: &person.Email,
			DisplayName: person.GivenName + " " + person.FamilyName, GivenName: &person.GivenName, FamilyName: &person.FamilyName, Now: now,
		}); err != nil {
			return err
		}
		return addEvent(ctx, queries, event{at: now, actorID: &actorID, action: "person.invited", objectType: "person", objectID: id})
	})
	const uniqueViolation = "23505"
	if broken, ok := errors.AsType[*pgconn.PgError](err); ok && broken.Code == uniqueViolation {
		return "", ErrPersonKnown
	}
	if err != nil {
		return "", fmt.Errorf("add a person: %w", err)
	}
	return id, nil
}

// WithdrawInvitation notes that the invitation of somebody no longer counts, because another one takes its place. It
// comes first: if the rest fails, everybody sees that no invitation is on its way. If the person has signed in or has
// another account than this one, the error is ErrPersonChanged.
func (s *Store) WithdrawInvitation(ctx context.Context, id, keycloakUserID, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		changed, err := queries.WithdrawInvitation(ctx, generated.WithdrawInvitationParams{ID: id, KeycloakUserID: keycloakUserID, Now: now})
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrPersonChanged
		}
		return addEvent(ctx, queries, event{at: now, actorID: &actorID, action: "person.invited_again", objectType: "person", objectID: id})
	})
	if err != nil {
		return fmt.Errorf("withdraw an invitation: %w", err)
	}
	return nil
}

// ChangeAccount gives somebody who is invited another account, on the same conditions.
func (s *Store) ChangeAccount(ctx context.Context, id, previous, next string, now time.Time) error {
	changed, err := s.queries.ChangeAccount(ctx, generated.ChangeAccountParams{ID: id, Previous: previous, Next: next, Now: now})
	if err != nil {
		return fmt.Errorf("change the account of a person: %w", err)
	}
	if changed == 0 {
		return ErrPersonChanged
	}
	return nil
}

// InvitationSent notes that the invitation for this account is on its way.
func (s *Store) InvitationSent(ctx context.Context, id, keycloakUserID string, now time.Time) error {
	if err := s.queries.InvitationSent(ctx, generated.InvitationSentParams{ID: id, KeycloakUserID: keycloakUserID, Now: now}); err != nil {
		return fmt.Errorf("note an invitation: %w", err)
	}
	return nil
}
