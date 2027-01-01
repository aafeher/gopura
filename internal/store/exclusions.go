package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/generated"
)

var (
	// ErrAlreadyExcluded means that these two roles exclude each other already.
	ErrAlreadyExcluded = errors.New("the roles exclude each other already")
	// ErrNoExclusion means that the application has no such exclusion, or that it has ended.
	ErrNoExclusion = errors.New("there is no such exclusion")
)

// RoleName is a role with its application.
type RoleName struct {
	ID, ApplicationID     string
	Name, ApplicationName Texts
}

// Exclusion is a pair of roles that nobody may have together, seen from an application.
type Exclusion struct {
	ID, Reason string
	// RoleID is a role of the application, Other one of this or of another application.
	RoleID   string
	RoleName Texts
	Other    RoleName
	// Both are the people who have both roles all the same, by name.
	Both []PersonName
}

// ExcludedBy is a role that somebody has, and because of which they may not get another one.
type ExcludedBy struct {
	Role   RoleName
	Reason string
}

// Exclusions returns those that a role of the application is part of.
func (s *Store) Exclusions(ctx context.Context, applicationID string) ([]Exclusion, error) {
	rows, err := s.queries.ExclusionsOfApplication(ctx, applicationID)
	if err != nil {
		return nil, fmt.Errorf("list the exclusions: %w", err)
	}
	exclusions, ids := make([]Exclusion, len(rows)), make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
		exclusions[i] = Exclusion{
			ID: row.ID, Reason: row.Reason, RoleID: row.RoleID, RoleName: row.RoleName,
			Other: RoleName{ID: row.OtherID, Name: row.OtherName, ApplicationID: row.OtherApplicationID, ApplicationName: row.OtherApplicationName},
		}
	}
	holders, err := s.queries.HoldersOfBoth(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list who has both roles: %w", err)
	}
	for i := range exclusions {
		for _, one := range holders {
			if one.ExclusionID == exclusions[i].ID {
				exclusions[i].Both = append(exclusions[i].Both, PersonName{ID: one.ID, DisplayName: one.DisplayName, Username: one.Username})
			}
		}
	}
	return exclusions, nil
}

// AddExclusion says that nobody may have both roles. Nobody loses one of them. The errors are ErrNoRole, if the first role is
// not one of the application or there is no other, and ErrAlreadyExcluded.
func (s *Store) AddExclusion(ctx context.Context, applicationID, roleID, otherRoleID, reason, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if _, err := queries.AddExclusion(ctx, generated.AddExclusionParams{
			ApplicationID: applicationID, RoleID: roleID, OtherRoleID: otherRoleID, Reason: reason, Now: now,
		}); errors.Is(err, pgx.ErrNoRows) {
			return ErrNoRole
		} else if err != nil {
			return err
		}
		return addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "role.exclusion_added", objectType: "role", objectID: roleID,
			after: map[string]any{"other_role_id": otherRoleID},
		})
	})
	if violates(err, "role_exclusion_active") {
		return ErrAlreadyExcluded
	}
	if err != nil {
		return fmt.Errorf("add an exclusion: %w", err)
	}
	return nil
}

// EndExclusion ends what AddExclusion has begun, from either of the two applications. The error is ErrNoExclusion.
func (s *Store) EndExclusion(ctx context.Context, applicationID, id, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		ended, err := queries.EndExclusion(ctx, generated.EndExclusionParams{ID: id, ApplicationID: applicationID, Now: now})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoExclusion
		}
		if err != nil {
			return err
		}
		return addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "role.exclusion_ended", objectType: "role", objectID: ended.RoleID,
			before: map[string]any{"other_role_id": ended.OtherRoleID},
		})
	})
	if err != nil {
		return fmt.Errorf("end an exclusion: %w", err)
	}
	return nil
}

// excludedFor returns what a person may not get because of the roles that they have: for a person and a role those roles.
func excludedFor(ctx context.Context, queries *generated.Queries, people ...string) (func(personID, roleID string) []ExcludedBy, error) {
	rows, err := queries.RolesExcludedFor(ctx, people)
	if err != nil {
		return nil, fmt.Errorf("list the excluded roles: %w", err)
	}
	return func(personID, roleID string) []ExcludedBy {
		var by []ExcludedBy
		for _, row := range rows {
			if row.PersonID == personID && row.ExcludedID == roleID {
				by = append(by, ExcludedBy{
					Role:   RoleName{ID: row.RoleID, Name: row.RoleName, ApplicationID: row.ApplicationID, ApplicationName: row.ApplicationName},
					Reason: row.Reason,
				})
			}
		}
		return by
	}, nil
}

// RoleKeys returns the keys of roles, each with the one of its application before it, by ID.
func (s *Store) RoleKeys(ctx context.Context, ids []string) (map[string]string, error) {
	rows, err := s.queries.RoleKeys(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the keys of roles: %w", err)
	}
	keys := make(map[string]string, len(rows))
	for _, row := range rows {
		keys[row.ID] = row.ApplicationKey + " / " + row.Key
	}
	return keys, nil
}
