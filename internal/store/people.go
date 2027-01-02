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
	// ErrOtherAddress means that the first sign-in of somebody comes with another address than their invitation.
	ErrOtherAddress = errors.New("the invitation went to another address")
	// ErrLeft means that somebody was deactivated.
	ErrLeft = errors.New("the person has left")
	// ErrNoManager means that nobody has the ID of the manager, or that they have left.
	ErrNoManager = errors.New("no such manager")
	// ErrManagerCircle means that the manager is the person, or reports to the person.
	ErrManagerCircle = errors.New("the manager reports to the person")
)

// The fields of a person, as the log names them.
const (
	fieldName  = "name"
	fieldEmail = "email"
)

const (
	// StatusInvited is the status of somebody who has not signed in yet.
	StatusInvited = "invited"
	// StatusActive is the status of somebody who can sign in, also if they are going to leave.
	StatusActive = "active"
	// StatusLeft is the status of somebody who was deactivated.
	StatusLeft = "left"
)

// PersonEntry is a person in the list.
type PersonEntry struct {
	ID       string
	Username string
	// Email is nil if the person has none.
	Email       *string
	DisplayName string
	Status      string
	// LastDay is the last day of somebody who is going to leave, or nil.
	LastDay *time.Time
	// InvitedAt is when the last invitation was sent, or nil.
	InvitedAt     *time.Time
	Administrator bool
	// Auditor says that the person may read the log and the reports, as an administrator may.
	Auditor bool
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
		people[i] = PersonEntry{
			ID: row.ID, Username: row.Username, Email: row.Email, DisplayName: row.DisplayName, Status: row.Status, LastDay: row.EndsOn,
			InvitedAt: row.InvitedAt, Administrator: row.Administrator, Auditor: row.Auditor,
		}
	}
	return people, more, nil
}

// PersonDetail is everything that the portal knows about a person.
type PersonDetail struct {
	PersonEntry
	KeycloakUserID string
	// Nil if nobody has told the portal.
	GivenName, FamilyName *string
	// Manager is nil if the person has none.
	Manager *Manager
	// Version changes with every change of the person.
	Version time.Time
}

// Manager is the manager of a person.
type Manager struct {
	ID, DisplayName, Username string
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
	person := PersonDetail{
		PersonEntry: PersonEntry{
			ID: row.ID, Username: row.Username, Email: row.Email, DisplayName: row.DisplayName, Status: row.Status, LastDay: row.EndsOn,
			InvitedAt: row.InvitedAt, Administrator: row.Administrator, Auditor: row.Auditor,
		},
		KeycloakUserID: row.KeycloakUserID, GivenName: row.GivenName, FamilyName: row.FamilyName, Version: row.UpdatedAt,
	}
	if row.ManagerID != nil {
		person.Manager = &Manager{ID: *row.ManagerID, DisplayName: *row.ManagerName, Username: *row.ManagerUsername}
	}
	return person, nil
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
// comes first: if the rest fails, everybody sees that no invitation is on its way. If the person has signed in or is not
// the one that was read, the error is ErrPersonChanged.
func (s *Store) WithdrawInvitation(ctx context.Context, person PersonDetail, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		changed, err := queries.WithdrawInvitation(ctx, generated.WithdrawInvitationParams{
			ID: person.ID, KeycloakUserID: person.KeycloakUserID, Version: person.Version, Now: now,
		})
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrPersonChanged
		}
		return addEvent(ctx, queries, event{at: now, actorID: &actorID, action: "person.invited_again", objectType: "person", objectID: person.ID})
	})
	if err != nil {
		return fmt.Errorf("withdraw an invitation: %w", err)
	}
	return nil
}

// Edit is what a person looks like after a change.
type Edit struct {
	GivenName, FamilyName string
	// Email is nil only for a person who has none.
	Email *string
	// ManagerID is nil if the person has none.
	ManagerID *string
	// Version is the one that whoever makes the change has seen.
	Version time.Time
	// WithdrawInvitation notes that the invitation no longer counts, because the new address gets another one.
	WithdrawInvitation bool
}

// EditPerson changes a person. Apply changes the account before the change is final: if that fails, nothing has happened
// here. It is not needed if only the manager is new. It does run if nothing is new, because an earlier attempt that
// failed may have changed the account. The errors are ErrNoPerson, ErrPersonChanged, ErrNoManager and ErrManagerCircle.
func (s *Store) EditPerson(ctx context.Context, id string, edit Edit, actorID string, now time.Time, apply func() error) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		seen, err := queries.PersonByID(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoPerson
		}
		if err != nil {
			return err
		}
		newManager := !equal(seen.ManagerID, edit.ManagerID)
		if newManager {
			// Always before the person, so that two changes never wait for each other.
			if err := queries.LockManagers(ctx); err != nil {
				return err
			}
		}
		before, err := queries.LockPerson(ctx, id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNoPerson
		case err != nil:
			return err
		case !before.UpdatedAt.Equal(edit.Version) || !equal(before.ManagerID, seen.ManagerID):
			return ErrPersonChanged
		case before.Status == StatusLeft:
			// An earlier invitation would work again after the return, also from the mailbox of a corrected address.
			return ErrLeft
		}
		var changed []string
		if !equal(before.GivenName, &edit.GivenName) || !equal(before.FamilyName, &edit.FamilyName) {
			changed = append(changed, fieldName)
		}
		if !equal(before.Email, edit.Email) {
			changed = append(changed, fieldEmail)
		}
		if len(changed) == 0 && !newManager {
			return apply()
		}
		if newManager && edit.ManagerID != nil {
			if err := checkManager(ctx, queries, id, *edit.ManagerID); err != nil {
				return err
			}
		}
		if err := queries.EditPerson(ctx, generated.EditPersonParams{
			ID: id, GivenName: &edit.GivenName, FamilyName: &edit.FamilyName, DisplayName: edit.GivenName + " " + edit.FamilyName,
			Email: edit.Email, ManagerID: edit.ManagerID, Now: now, Withdraw: edit.WithdrawInvitation,
		}); err != nil {
			return err
		}
		if len(changed) > 0 {
			// Not what they were: the log holds no personal data.
			if err := addEvent(ctx, queries, event{
				at: now, actorID: &actorID, action: "person.changed", objectType: "person", objectID: id, after: map[string]any{"fields": changed},
			}); err != nil {
				return err
			}
		}
		if newManager {
			if err := addEvent(ctx, queries, event{
				at: now, actorID: &actorID, action: "person.manager_changed", objectType: "person", objectID: id,
				before: map[string]any{"manager_id": before.ManagerID}, after: map[string]any{"manager_id": edit.ManagerID},
			}); err != nil {
				return err
			}
		}
		if edit.WithdrawInvitation {
			if err := addEvent(ctx, queries, event{at: now, actorID: &actorID, action: "person.invited_again", objectType: "person", objectID: id}); err != nil {
				return err
			}
		}
		if len(changed) > 0 {
			return apply()
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("change a person: %w", err)
	}
	return nil
}

func checkManager(ctx context.Context, queries *generated.Queries, id, managerID string) error {
	if stays, err := staysHere(ctx, queries, managerID); err != nil {
		return err
	} else if !stays {
		return ErrNoManager
	}
	circle, err := queries.ReportsTo(ctx, generated.ReportsToParams{ID: managerID, Other: id})
	if err == nil && circle {
		err = ErrManagerCircle
	}
	return err
}

// equal compares two values of which each can be missing.
func equal[T comparable](one, other *T) bool {
	return one == other || one != nil && other != nil && *one == *other
}

// ChangeAccount gives somebody who is invited the account that was made for this address. If the person has signed in, or
// has another address or account by now, the error is ErrPersonChanged. If the person was deactivated in the meantime, the
// account is noted, a job disables it, and the error is ErrLeft.
func (s *Store) ChangeAccount(ctx context.Context, id, previous, next, email string, now time.Time) error {
	left := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		status, err := s.queries.WithTx(tx).ChangeAccount(ctx, generated.ChangeAccountParams{
			ID: id, Previous: previous, Next: next, Email: email, Now: now,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPersonChanged
		}
		if err != nil || status != StatusLeft {
			return err
		}
		left = true
		return s.addJob(ctx, tx, AccountJob{PersonID: id})
	})
	if err == nil && left {
		err = ErrLeft
	}
	if err != nil {
		return fmt.Errorf("change the account of a person: %w", err)
	}
	return nil
}

// InvitationSent notes that the invitation for this account is on its way to this address. It notes nothing if the person
// has another one by now.
func (s *Store) InvitationSent(ctx context.Context, id, keycloakUserID, email string, now time.Time) error {
	if err := s.queries.InvitationSent(ctx, generated.InvitationSentParams{ID: id, KeycloakUserID: keycloakUserID, Email: email, Now: now}); err != nil {
		return fmt.Errorf("note an invitation: %w", err)
	}
	return nil
}
