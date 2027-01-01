package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/generated"
)

// ErrNoDrift means that there is no such difference, or not any more.
var ErrNoDrift = errors.New("there is no such difference")

// How what is approved and what is real can differ.
const (
	DriftExtra   = "extra"   // Somebody has a role that nobody has approved.
	DriftMissing = "missing" // Somebody does not have a role that is approved.
)

// Held is a role that an account really has in the sign-in engine, whatever gave it.
type Held struct{ AccountID, AccountName, ApplicationID, RoleKey string }

// Drift is a difference between what is approved and what the sign-in engine gives.
type Drift struct {
	ID, Kind string
	Since    time.Time
	// Person is nil if the portal does not know the account.
	Person      *PersonName
	AccountName string
	// RoleID is nil if the portal does not know the role.
	RoleID          *string
	RoleName        Texts
	RoleKey         string
	ApplicationID   string
	ApplicationName Texts
}

// DriftScope returns what has to be compared: the accounts that should have a role, and the applications.
func (s *Store) DriftScope(ctx context.Context) (accounts, applications []string, err error) {
	if accounts, err = s.queries.DriftAccounts(ctx); err != nil {
		return nil, nil, fmt.Errorf("list who should have a role: %w", err)
	}
	if applications, err = s.queries.DriftApplications(ctx); err != nil {
		return nil, nil, fmt.Errorf("list the applications that are compared: %w", err)
	}
	return accounts, applications, nil
}

// difference is what makes two of them the same one.
type difference struct{ account, application, role, kind string }

// NoteDrift compares what the accounts have with what is approved. It notes what is new, and that what a check before has
// found is gone. Nothing is repaired: a person decides. Administrators get a message if something is new.
func (s *Store) NoteDrift(ctx context.Context, held []Held, accounts int, applications []string, started, now time.Time) error {
	params := generated.DifferencesParams{Checked: applications, Started: started}
	for _, one := range held {
		params.AccountIds = append(params.AccountIds, one.AccountID)
		params.AccountNames = append(params.AccountNames, one.AccountName)
		params.ApplicationIds = append(params.ApplicationIds, one.ApplicationID)
		params.RoleKeys = append(params.RoleKeys, one.RoleKey)
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := queries.LockDriftChecks(ctx); err != nil {
			return err
		}
		open, err := queries.OpenDrift(ctx)
		if err != nil {
			return err
		}
		before := map[difference]string{}
		for _, row := range open {
			before[difference{row.AccountID, row.ApplicationID, row.RoleKey, row.Kind}] = row.ID
		}
		found, err := queries.Differences(ctx, params)
		if err != nil {
			return err
		}
		news := false
		for _, row := range found {
			same := difference{row.AccountID, row.ApplicationID, row.RoleKey, row.Kind}
			if _, known := before[same]; known {
				delete(before, same)
				continue
			}
			news = true
			if _, err := queries.AddDrift(ctx, generated.AddDriftParams{
				PersonID: row.PersonID, RoleID: row.RoleID, AccountID: row.AccountID, AccountName: row.AccountName,
				ApplicationID: row.ApplicationID, RoleKey: row.RoleKey, Kind: row.Kind, Now: now,
			}); err != nil {
				return err
			}
			if err := addEvent(ctx, queries, driftEvent("access.drift_found", nil, now, row.ApplicationID, row.PersonID, row.RoleID, row.RoleKey, row.Kind)); err != nil {
				return err
			}
		}
		for _, id := range before {
			// Somebody may have it corrected at this moment.
			if _, err := resolveDrift(ctx, queries, id, nil, now); err != nil && !errors.Is(err, ErrNoDrift) {
				return err
			}
		}
		check, err := queries.AddDriftCheck(ctx, generated.AddDriftCheckParams{StartedAt: started, Now: now, Accounts: int32(accounts)}) //nolint:gosec // Nobody has two billion accounts.
		if err != nil || !news {
			return err
		}
		administrators, err := queries.AdministratorsBut(ctx, []string{})
		if err != nil {
			return err
		}
		for _, id := range administrators {
			if err := s.addJob(ctx, tx, DriftNoticeJob{CheckID: check, PersonID: id}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("compare what is approved with what is real: %w", err)
	}
	return nil
}

// driftEvent names no account: its name can be personal. Its ID would say nothing to anybody.
func driftEvent(action string, actorID *string, now time.Time, applicationID string, personID, roleID *string, roleKey, kind string) event {
	entry := event{
		at: now, actorID: actorID, action: action, objectType: "application", objectID: applicationID, after: map[string]any{"difference": kind},
	}
	if personID != nil {
		entry.after["person_id"] = *personID
	}
	if roleID != nil {
		entry.after["role_id"] = *roleID
	} else {
		entry.after["key"] = roleKey
	}
	return entry
}

func resolveDrift(ctx context.Context, queries *generated.Queries, id string, actorID *string, now time.Time) (generated.ResolveDriftRow, error) {
	resolution, action := "gone", "access.drift_gone"
	if actorID != nil {
		resolution, action = "corrected", "access.drift_corrected"
	}
	row, err := queries.ResolveDrift(ctx, generated.ResolveDriftParams{ID: id, ActorID: actorID, Resolution: resolution, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrNoDrift
	}
	if err != nil {
		return row, err
	}
	return row, addEvent(ctx, queries, driftEvent(action, actorID, now, row.ApplicationID, row.PersonID, row.RoleID, row.RoleKey, row.Kind))
}

// Drift returns what differs, the oldest first.
func (s *Store) Drift(ctx context.Context) ([]Drift, error) {
	rows, err := s.queries.OpenDrift(ctx)
	if err != nil {
		return nil, fmt.Errorf("list what differs: %w", err)
	}
	all := make([]Drift, len(rows))
	for i, row := range rows {
		all[i] = Drift{
			ID: row.ID, Kind: row.Kind, Since: row.DetectedAt, Person: personName(row.PersonID, row.PersonName, row.PersonUsername),
			AccountName: row.AccountName, RoleID: row.RoleID, RoleName: row.RoleName, RoleKey: row.RoleKey,
			ApplicationID: row.ApplicationID, ApplicationName: row.ApplicationName,
		}
	}
	return all, nil
}

// CorrectDrift makes the sign-in engine give what is approved. If that does not help, the next check finds the difference
// again. The error is ErrNoDrift.
func (s *Store) CorrectDrift(ctx context.Context, id, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := resolveDrift(ctx, s.queries.WithTx(tx), id, &actorID, now)
		if err != nil {
			return err
		}
		if row.PersonID != nil && row.RoleID != nil {
			// What is approved by now counts, not what the check has found.
			if _, err := s.jobs.InsertTx(ctx, tx, MembershipJob{PersonID: *row.PersonID, RoleID: *row.RoleID}, &onlyOne); err != nil {
				return err
			}
		}
		if row.Kind == DriftMissing {
			// Perhaps the group of the role has lost the role, or is gone.
			_, err := s.jobs.InsertTx(ctx, tx, ApplicationJob{ApplicationID: row.ApplicationID}, &onlyOne)
			return err
		}
		return s.addJob(ctx, tx, DriftJob{DriftID: id})
	})
	if err != nil {
		return fmt.Errorf("correct a difference: %w", err)
	}
	return nil
}

// DriftToTake is a role that an account has without an approval.
type DriftToTake struct {
	AccountID, ApplicationID, RoleKey string
	// RoleID is empty if the portal does not know the role.
	RoleID string
	// Known says that the portal knows the person. Then it takes care of the group of the role itself.
	Known bool
}

// DriftToTake returns what somebody wants to have corrected.
func (s *Store) DriftToTake(ctx context.Context, id string) (DriftToTake, error) {
	row, err := s.queries.DriftToTake(ctx, id)
	if err != nil {
		return DriftToTake{}, fmt.Errorf("read a difference: %w", err)
	}
	return DriftToTake(row), nil
}

// DriftNotice is a message to an administrator about what differs.
type DriftNotice struct {
	Email string
	// Language is empty if the person has not chosen one.
	Language string
	Open     int64
}

// DriftNotice returns what a message has to say. The second result is false if there is nothing to say any more: the person
// has no address or is no administrator, or nothing differs.
func (s *Store) DriftNotice(ctx context.Context, job DriftNoticeJob) (DriftNotice, bool, error) {
	recipient, err := s.queries.Recipient(ctx, job.PersonID)
	if err != nil {
		return DriftNotice{}, false, fmt.Errorf("read whom a message is for: %w", err)
	}
	administrator, err := s.queries.IsAdministrator(ctx, job.PersonID)
	if err != nil {
		return DriftNotice{}, false, fmt.Errorf("read whether somebody is an administrator: %w", err)
	}
	open, err := s.queries.CountDrift(ctx)
	if err != nil {
		return DriftNotice{}, false, fmt.Errorf("count what differs: %w", err)
	}
	if !administrator || open == 0 || recipient.Email == nil || recipient.Status != StatusActive {
		return DriftNotice{}, false, nil
	}
	return DriftNotice{Email: *recipient.Email, Language: recipient.Locale, Open: open}, true, nil
}
