package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/generated"
)

const administrator = "administrator"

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
		if err := queries.LockFirstAdministrator(ctx); err != nil {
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
