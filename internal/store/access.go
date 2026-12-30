package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/generated"
)

var (
	// ErrNoRequest means that there is no request with this ID, or that it is not one of this person.
	ErrNoRequest = errors.New("no such request")
	// ErrAlreadyRequested means that another request for the same person and role waits for a decision.
	ErrAlreadyRequested = errors.New("the role is requested already")
	// ErrRequestClosed means that the request was approved, rejected or cancelled before.
	ErrRequestClosed = errors.New("the request is closed already")
)

// What a request can be.
const (
	RequestPending   = "pending"
	RequestCancelled = "cancelled"
)

// RequestableRole is a role that people can ask for.
type RequestableRole struct {
	ID                string
	Name, Description Texts
	// MaxDays is nil if there is no limit.
	MaxDays     *int32
	Application RequestableApplication
	// PendingID is the request of this person that waits for a decision. It is empty if there is none.
	PendingID string
}

// RequestableApplication is the application of such a role.
type RequestableApplication struct {
	ID, Key           string
	Name, Description Texts
	URL               string
}

// RequestableRoles returns the roles that people can ask for, by application.
func (s *Store) RequestableRoles(ctx context.Context, personID string) ([]RequestableRole, error) {
	rows, err := s.queries.RequestableRoles(ctx, personID)
	if err != nil {
		return nil, fmt.Errorf("list the roles that can be requested: %w", err)
	}
	roles := make([]RequestableRole, len(rows))
	for i, row := range rows {
		roles[i] = RequestableRole{
			ID: row.ID, Name: row.Name, Description: row.Description, MaxDays: row.MaxDays, PendingID: row.PendingID,
			Application: RequestableApplication{
				ID: row.ApplicationID, Key: row.ApplicationKey, Name: row.ApplicationName, Description: row.ApplicationDescription, URL: row.ApplicationUrl,
			},
		}
	}
	return roles, nil
}

// NewAccessRequest is a request that somebody makes.
type NewAccessRequest struct {
	SubjectID, RoleID, Reason string
	// LastDay is a day, see access.Today.
	LastDay time.Time
}

// AddAccessRequest saves a request, if the rules allow it, and returns the ID. The errors are ErrNoRole, ErrAlreadyRequested
// and those of access.Wish.
func (s *Store) AddAccessRequest(ctx context.Context, wanted NewAccessRequest, requesterID string, today, now time.Time) (string, error) {
	id := ""
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		role, err := queries.RoleToRequest(ctx, generated.RoleToRequestParams{
			RoleID: wanted.RoleID, SubjectID: wanted.SubjectID, RequesterID: requesterID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoRole
		}
		if err != nil {
			return err
		}
		if err := (access.Wish{
			Request: access.Request{
				RequesterID: requesterID, SubjectID: wanted.SubjectID, ApproverKind: role.ApproverKind,
				Manager: approver(role.ManagerID, role.ManagerActive), Owner: approver(role.OwnerID, role.OwnerActive),
				Chosen: approver(role.ChosenID, role.ChosenActive),
			},
			Requestable: role.Requestable, MaxDays: role.MaxDays, Today: today, LastDay: wanted.LastDay,
			OtherAdministrator: role.OtherAdministrator,
		}).Check(); err != nil {
			return err
		}
		if id, err = queries.AddAccessRequest(ctx, generated.AddAccessRequestParams{
			RequesterID: requesterID, SubjectID: wanted.SubjectID, RoleID: wanted.RoleID, Reason: wanted.Reason, ValidUntil: wanted.LastDay, Now: now,
		}); err != nil {
			return err
		}
		return addEvent(ctx, queries, event{
			at: now, actorID: &requesterID, action: "request.added", objectType: "access_request", objectID: id,
			after: map[string]any{
				"subject_id": wanted.SubjectID, "role_id": wanted.RoleID, "valid_until": wanted.LastDay.Format(time.DateOnly),
			},
		})
	})
	if violates(err, "access_request_pending") {
		return "", ErrAlreadyRequested
	}
	if err != nil {
		return "", fmt.Errorf("add a request: %w", err)
	}
	return id, nil
}

func approver(id *string, active bool) *access.Person {
	if id == nil {
		return nil
	}
	return &access.Person{ID: *id, Active: active}
}

// AccessRequest is a request as the people in it see it.
type AccessRequest struct {
	ID, RequesterID, SubjectID, Reason, Status string
	RoleID, ApplicationID                      string
	RoleName, ApplicationName                  Texts
	LastDay, CreatedAt                         time.Time
	// ClosedAt is nil as long as the request waits for a decision.
	ClosedAt *time.Time
	// Decider is the person whose decision it waits for. It is nil if it waits for the administrators, or no longer.
	Decider *PersonName
}

// AccessRequestsOf returns the requests that somebody has made or that are about them, newest first, and whether there are
// more. An empty ID begins with the newest one, otherwise the list goes on after that request.
func (s *Store) AccessRequestsOf(ctx context.Context, personID, after string, most int32) (requests []AccessRequest, more bool, err error) {
	params := generated.AccessRequestsOfParams{PersonID: personID, Most: most + 1}
	if after != "" {
		params.BeforeID = &after
	}
	requests, err = s.accessRequests(ctx, params)
	if len(requests) > int(most) {
		requests, more = requests[:most], true
	}
	return requests, more, err
}

// AccessRequestOf returns one request that somebody has made or that is about them. The error is ErrNoRequest.
func (s *Store) AccessRequestOf(ctx context.Context, personID, id string) (AccessRequest, error) {
	requests, err := s.accessRequests(ctx, generated.AccessRequestsOfParams{PersonID: personID, OnlyID: &id, Most: 1})
	if err == nil && len(requests) == 0 {
		err = ErrNoRequest
	}
	if err != nil {
		return AccessRequest{}, err
	}
	return requests[0], nil
}

func (s *Store) accessRequests(ctx context.Context, params generated.AccessRequestsOfParams) ([]AccessRequest, error) {
	rows, err := s.queries.AccessRequestsOf(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list the requests: %w", err)
	}
	requests := make([]AccessRequest, len(rows))
	for i, row := range rows {
		requests[i] = AccessRequest{
			ID: row.ID, RequesterID: row.RequesterID, SubjectID: row.SubjectID, Reason: row.Reason, Status: row.Status,
			RoleID: row.RoleID, ApplicationID: row.ApplicationID, RoleName: row.RoleName, ApplicationName: row.ApplicationName,
			LastDay: row.ValidUntil, CreatedAt: row.CreatedAt, ClosedAt: row.ClosedAt,
		}
		if row.Status != RequestPending {
			continue
		}
		decider := access.Request{
			RequesterID: row.RequesterID, SubjectID: row.SubjectID, ApproverKind: row.ApproverKind,
			Manager: approver(row.ManagerID, row.ManagerActive), Owner: approver(row.OwnerID, row.OwnerActive),
			Chosen: approver(row.ChosenID, row.ChosenActive),
		}.Decider()
		for _, one := range []struct{ id, name, username *string }{
			{row.ManagerID, row.ManagerName, row.ManagerUsername},
			{row.OwnerID, row.OwnerName, row.OwnerUsername},
			{row.ChosenID, row.ChosenName, row.ChosenUsername},
		} {
			if one.id != nil && *one.id == decider {
				requests[i].Decider = &PersonName{ID: *one.id, DisplayName: *one.name, Username: *one.username}
			}
		}
	}
	return requests, nil
}

// CancelAccessRequest takes a request back, as long as nobody has decided about it. Only whoever has made it can do that.
// The errors are ErrNoRequest and ErrRequestClosed.
func (s *Store) CancelAccessRequest(ctx context.Context, id, actorID string, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		request, err := queries.LockAccessRequest(ctx, id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNoRequest
		case err != nil:
			return err
		case request.RequesterID != actorID:
			return ErrNoRequest
		case request.Status == RequestCancelled:
			return nil // A second click.
		case request.Status != RequestPending:
			return ErrRequestClosed
		}
		if err := queries.CloseAccessRequest(ctx, generated.CloseAccessRequestParams{ID: id, Status: RequestCancelled, Now: now}); err != nil {
			return err
		}
		return addEvent(ctx, queries, cancelled(id, request.SubjectID, request.RoleID, actorID, now))
	})
	if err != nil {
		return fmt.Errorf("cancel a request: %w", err)
	}
	return nil
}

func cancelled(id, subjectID, roleID, actorID string, now time.Time) event {
	return event{
		at: now, actorID: &actorID, action: "request.cancelled", objectType: "access_request", objectID: id,
		after: map[string]any{"subject_id": subjectID, "role_id": roleID},
	}
}
