package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/generated"
)

const (
	administrator = "administrator"
	auditor       = "auditor"
)

var (
	// ErrNotAdministrator means that whoever wants to change something is no longer an administrator.
	ErrNotAdministrator = errors.New("not an administrator")
	// ErrNotActive means that somebody has not signed in yet, or has left.
	ErrNotActive = errors.New("the person is not active")
	// ErrOwnRole means that somebody wanted to end their own role.
	ErrOwnRole = errors.New("nobody ends their own role")
	// ErrOwnAccount means that somebody wanted to deactivate themselves, or to change their own last day.
	ErrOwnAccount = errors.New("nobody deactivates themselves")
	// ErrLastAdministrator means that afterwards no administrator without a leaving date would be there.
	ErrLastAdministrator = errors.New("no administrator would stay")
)

// HadAdministrator says whether the portal has, or ever had, an administrator.
func (s *Store) HadAdministrator(ctx context.Context) (bool, error) {
	had, err := s.queries.HadAdministrator(ctx)
	if err != nil {
		return false, fmt.Errorf("look for an administrator: %w", err)
	}
	return had, nil
}

// AddFirstAdministrator saves the person and makes them an administrator. It returns false, and changes nothing, if there
// ever was one: otherwise a restart would bring back somebody who lost the role.
func (s *Store) AddFirstAdministrator(ctx context.Context, person Person, now time.Time) (bool, error) {
	added := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := queries.LockAdministrators(ctx); err != nil {
			return err
		}
		had, err := queries.HadAdministrator(ctx)
		if err != nil || had {
			return err
		}
		id, err := savePerson(ctx, queries, person, now)
		if err != nil {
			return err
		}
		if err := queries.AddPortalRole(ctx, generated.AddPortalRoleParams{PersonID: id, Role: administrator, Now: now}); err != nil {
			return err
		}
		added = true
		return addEvent(ctx, queries, event{
			at: now, action: "portal_role.granted", objectType: "person", objectID: id, after: map[string]any{"role": administrator},
		})
	})
	if err != nil {
		return false, fmt.Errorf("add the first administrator: %w", err)
	}
	return added, nil
}

// SetAdministrator gives somebody who is active the role of an administrator, or ends it. If nothing changes, nothing is
// logged. Nobody ends their own role, so there always is an administrator. The errors are ErrNoPerson, ErrNotActive,
// ErrOwnRole, ErrLastAdministrator and ErrNotAdministrator.
func (s *Store) SetAdministrator(ctx context.Context, id string, wanted bool, actorID string, now time.Time) error {
	return s.setPortalRole(ctx, id, administrator, wanted, actorID, now)
}

// SetAuditor does the same with the role of an auditor, who reads the log and the reports and changes nothing. The errors
// are the same, without ErrLastAdministrator.
func (s *Store) SetAuditor(ctx context.Context, id string, wanted bool, actorID string, now time.Time) error {
	return s.setPortalRole(ctx, id, auditor, wanted, actorID, now)
}

func (s *Store) setPortalRole(ctx context.Context, id, role string, wanted bool, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := lockAdministrators(ctx, queries, actorID); err != nil {
			return err
		}
		person, err := queries.PersonByID(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoPerson
		}
		if err != nil || map[string]bool{administrator: person.Administrator, auditor: person.Auditor}[role] == wanted {
			return err
		}
		if wanted {
			if person.Status != StatusActive {
				return ErrNotActive
			}
			if err := queries.AddPortalRole(ctx, generated.AddPortalRoleParams{PersonID: id, Role: role, Now: now}); err != nil {
				return err
			}
			return addEvent(ctx, queries, event{
				at: now, actorID: &actorID, action: "portal_role.granted", objectType: "person", objectID: id, after: map[string]any{"role": role},
			})
		}
		if id == actorID {
			return ErrOwnRole
		}
		if _, err := queries.EndPortalRole(ctx, generated.EndPortalRoleParams{PersonID: id, Role: role, Now: now}); err != nil {
			return err
		}
		if role == administrator {
			if err := someAdministratorStays(ctx, queries); err != nil {
				return err
			}
		}
		return addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "portal_role.ended", objectType: "person", objectID: id, before: map[string]any{"role": role},
		})
	})
	if err != nil {
		return fmt.Errorf("change who has the role %s: %w", role, err)
	}
	return nil
}

// lockAdministrators waits until nobody else changes who is an administrator, and then checks the actor again. Otherwise
// two people could end the roles of each other.
func lockAdministrators(ctx context.Context, queries *generated.Queries, actorID string) error {
	if err := queries.LockAdministrators(ctx); err != nil {
		return err
	}
	allowed, err := queries.IsAdministrator(ctx, actorID)
	if err == nil && !allowed {
		err = ErrNotAdministrator
	}
	return err
}

// someAdministratorStays refuses a change after which every administrator would have a leaving date. Whoever makes the change
// can have one too.
func someAdministratorStays(ctx context.Context, queries *generated.Queries) error {
	stays, err := queries.SomeAdministratorStays(ctx)
	if err == nil && !stays {
		err = ErrLastAdministrator
	}
	return err
}

// SetActive deactivates somebody, or takes that back. Whoever is deactivated has no session, no access, no role in the portal,
// no deputy and no open request from now on, and is the deputy of nobody. Jobs pass it on to the sign-in engine. None of it
// comes back. If nothing changes, nothing is logged. The errors are ErrNoPerson, ErrOwnAccount, ErrLastAdministrator and
// ErrNotAdministrator.
func (s *Store) SetActive(ctx context.Context, id string, wanted bool, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := lockAdministrators(ctx, queries, actorID); err != nil {
			return err
		}
		// A sign-in at the same moment waits for this, or this waits for it and ends its session.
		before, err := queries.LockPerson(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoPerson
		}
		if err != nil || (before.Status != StatusLeft) == wanted {
			return err
		}
		if id == actorID {
			return ErrOwnAccount
		}
		if !wanted {
			// The time zone is not known here. A deputy whose last day has just ended counts as ended by this, so none is missing in the log.
			return s.deactivate(ctx, tx, id, before.Status, &actorID, now.UTC().AddDate(0, 0, -1).Truncate(24*time.Hour), now)
		}
		// Whoever was deactivated by 0.1.0 may still have access, if the job that ends it has not run since the update.
		if err := s.endAccessOf(ctx, tx, id, &actorID, now); err != nil {
			return err
		}
		after, err := queries.Reactivate(ctx, generated.ReactivateParams{ID: id, Now: now})
		if err != nil {
			return err
		}
		if err := addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "person.returned", objectType: "person", objectID: id,
			before: map[string]any{"status": before.Status}, after: map[string]any{"status": after},
		}); err != nil {
			return err
		}
		return s.addJob(ctx, tx, AccountJob{PersonID: id})
	})
	if err != nil {
		return fmt.Errorf("change whether a person is active: %w", err)
	}
	return nil
}

// SetLastDay says when somebody is going to leave, or with nil that they stay. When that day is over, Leave deactivates them.
// If nothing changes, nothing is logged. The errors are ErrNoPerson, ErrLeft, ErrOwnAccount, ErrLastAdministrator and
// ErrNotAdministrator.
func (s *Store) SetLastDay(ctx context.Context, id string, day *time.Time, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := lockAdministrators(ctx, queries, actorID); err != nil {
			return err
		}
		before, err := queries.LockPerson(ctx, id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNoPerson
		case err != nil:
			return err
		case before.Status == StatusLeft:
			return ErrLeft
		case id == actorID:
			return ErrOwnAccount
		case before.EndsOn == nil && day == nil || before.EndsOn != nil && day != nil && before.EndsOn.Equal(*day):
			return nil
		}
		if err := queries.SetLastDay(ctx, generated.SetLastDayParams{ID: id, EndsOn: day, Now: now}); err != nil {
			return err
		}
		if err := someAdministratorStays(ctx, queries); err != nil {
			return err
		}
		return addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "person.last_day_changed", objectType: "person", objectID: id,
			before: map[string]any{"ends_on": dayOrNothing(before.EndsOn)}, after: map[string]any{"ends_on": dayOrNothing(day)},
		})
	})
	if err != nil {
		return fmt.Errorf("change the last day of a person: %w", err)
	}
	return nil
}

func dayOrNothing(day *time.Time) any {
	if day == nil {
		return nil
	}
	return day.Format(time.DateOnly)
}

// Leave deactivates everybody whose last day is over. If that fails for somebody, the others leave all the same.
func (s *Store) Leave(ctx context.Context, today, now time.Time) error {
	people, err := s.queries.PeopleToDeactivate(ctx, today)
	if err != nil {
		return fmt.Errorf("list who has to leave: %w", err)
	}
	var problems []error
	for _, id := range people {
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			queries := s.queries.WithTx(tx)
			if err := queries.LockAdministrators(ctx); err != nil {
				return err
			}
			person, err := queries.LockPerson(ctx, id)
			switch {
			case err != nil:
				return err
			case person.Status == StatusLeft:
				return s.endAccessOf(ctx, tx, id, nil, now)
			case person.EndsOn == nil || !person.EndsOn.Before(today):
				return nil // Somebody has just changed it.
			}
			return s.deactivate(ctx, tx, id, person.Status, nil, today, now)
		}); err != nil {
			problems = append(problems, fmt.Errorf("deactivate %s, whose last day is over: %w", id, err))
		}
	}
	return errors.Join(problems...)
}

// deactivate ends everything that somebody has. The actor is nil if it is the portal itself. The locks of the administrators
// and of the person come first.
func (s *Store) deactivate(ctx context.Context, tx pgx.Tx, id, status string, actorID *string, today, now time.Time) error {
	queries := s.queries.WithTx(tx)
	if err := queries.Deactivate(ctx, generated.DeactivateParams{ID: id, Now: now}); err != nil {
		return err
	}
	if err := queries.EndSessionsOfPerson(ctx, generated.EndSessionsOfPersonParams{PersonID: id, Now: now}); err != nil {
		return err
	}
	requests, err := queries.CancelRequestsAbout(ctx, generated.CancelRequestsAboutParams{PersonID: id, Now: now})
	if err != nil {
		return err
	}
	for _, request := range requests {
		if err := addEvent(ctx, queries, cancelled(request.ID, request.SubjectID, request.RoleID, actorID, now)); err != nil {
			return err
		}
	}
	roles, err := queries.EndPortalRoles(ctx, generated.EndPortalRolesParams{PersonID: id, Now: now})
	if err != nil {
		return err
	}
	if len(roles) > 0 {
		if err := someAdministratorStays(ctx, queries); err != nil {
			return err
		}
	}
	for _, role := range roles {
		if err := addEvent(ctx, queries, event{
			at: now, actorID: actorID, action: "portal_role.ended", objectType: "person", objectID: id, before: map[string]any{"role": role},
		}); err != nil {
			return err
		}
	}
	if err := s.endAccessOf(ctx, tx, id, actorID, now); err != nil {
		return err
	}
	// Otherwise the same people would decide again if the person comes back.
	if err := endDeputies(ctx, queries, generated.EndDeputiesParams{PersonID: id, DeputyID: &id, Now: now}, actorID, today); err != nil {
		return err
	}
	if err := addEvent(ctx, queries, event{
		at: now, actorID: actorID, action: "person.left", objectType: "person", objectID: id,
		before: map[string]any{"status": status}, after: map[string]any{"status": StatusLeft},
	}); err != nil {
		return err
	}
	return s.addJob(ctx, tx, AccountJob{PersonID: id})
}

func (s *Store) endAccessOf(ctx context.Context, tx pgx.Tx, id string, actorID *string, now time.Time) error {
	ended, err := s.queries.WithTx(tx).EndAssignmentsOf(ctx, generated.EndAssignmentsOfParams{PersonID: id, Now: now})
	if err != nil {
		return err
	}
	for _, assignment := range ended {
		if err := s.passOnEnd(ctx, tx, endOf{assignment.ID, id, assignment.RoleID, "left", ""}, actorID, now); err != nil {
			return err
		}
	}
	return nil
}

// event is an entry of the log. It holds no secrets and no personal data: people appear by their ID.
type event struct {
	at         time.Time
	actorID    *string // Nil if it was the portal itself.
	action     string
	objectType string
	objectID   string
	before     map[string]any
	after      map[string]any
}

// addEvent writes to the log, in the transaction of what it describes.
func addEvent(ctx context.Context, queries *generated.Queries, e event) error {
	params := generated.AddAuditEventParams{
		At: e.at, ActorID: e.actorID, Action: e.action, ObjectType: e.objectType, ObjectID: e.objectID,
	}
	for _, part := range []struct {
		value map[string]any
		into  *[]byte
	}{{e.before, &params.Before}, {e.after, &params.After}} {
		if part.value == nil {
			continue
		}
		content, err := json.Marshal(part.value)
		if err != nil {
			return fmt.Errorf("write to the log: %w", err)
		}
		*part.into = content
	}
	return queries.AddAuditEvent(ctx, params)
}

// Settings are what somebody has chosen for themselves. Nil changes nothing.
type Settings struct {
	Locale, Theme *string
}

// SaveSettings stores what a person has chosen. It gives no access, so the log does not mention it.
func (s *Store) SaveSettings(ctx context.Context, id string, settings Settings) error {
	if err := s.queries.SaveSettings(ctx, generated.SaveSettingsParams{ID: id, Locale: settings.Locale, Theme: settings.Theme}); err != nil {
		return fmt.Errorf("save the settings of a person: %w", err)
	}
	return nil
}
