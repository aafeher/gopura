package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	// ErrAlreadyHeld means that the person has the role at least as long already.
	ErrAlreadyHeld = errors.New("the person has the role that long already")
	// ErrRequestClosed means that the request was approved, rejected or cancelled before.
	ErrRequestClosed = errors.New("the request is closed already")
)

// What a request can be.
const (
	RequestPending   = "pending"
	RequestApproved  = "approved"
	RequestRejected  = "rejected"
	RequestCancelled = "cancelled"
)

// In which capacity somebody decides in the place of somebody else.
const (
	AsDeputy        = "deputy"
	AsOwner         = "owner"
	AsAdministrator = "administrator"
)

const (
	joins  = "keycloak_add"
	leaves = "keycloak_remove"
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
	// HeldUntil is the last day if the person has the role now, otherwise nil.
	HeldUntil *time.Time
	// ExcludedBy are roles that the person has, so that they may not get this one.
	ExcludedBy []ExcludedBy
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
	excludedBy, err := excludedFor(ctx, s.queries, personID)
	if err != nil {
		return nil, err
	}
	roles := make([]RequestableRole, len(rows))
	for i, row := range rows {
		roles[i] = RequestableRole{
			ID: row.ID, Name: row.Name, Description: row.Description, MaxDays: row.MaxDays, PendingID: row.PendingID, HeldUntil: row.HeldUntil,
			ExcludedBy: excludedBy(personID, row.ID),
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

// AddAccessRequest saves a request, if the rules allow it, and returns the ID. The errors are ErrNoRole, ErrAlreadyRequested,
// ErrAlreadyHeld and those of access.Wish.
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
		if role.HeldUntil != nil && wanted.LastDay.Before(access.FirstDay(today, role.HeldUntil)) {
			return ErrAlreadyHeld
		}
		excludedBy, err := excludedFor(ctx, queries, wanted.SubjectID)
		if err != nil {
			return err
		}
		rows, err := queries.StepsToRequest(ctx, wanted.RoleID)
		if err != nil {
			return err
		}
		steps := make([]access.Request, len(rows))
		for i, row := range rows {
			steps[i] = access.Request{
				RequesterID: requesterID, SubjectID: wanted.SubjectID, ApproverKind: row.ApproverKind,
				Manager: approver(role.ManagerID, role.ManagerActive), Owner: approver(role.OwnerID, role.OwnerActive),
				Chosen: approver(row.ChosenID, row.ChosenActive),
			}
		}
		if err := (access.Wish{
			Steps:       steps,
			Requestable: role.Requestable, Excluded: len(excludedBy(wanted.SubjectID, wanted.RoleID)) > 0, MaxDays: role.MaxDays, Today: today, LastDay: wanted.LastDay,
			OtherAdministrator: role.OtherAdministrator,
		}).Check(); err != nil {
			return err
		}
		if id, err = queries.AddAccessRequest(ctx, generated.AddAccessRequestParams{
			RequesterID: requesterID, SubjectID: wanted.SubjectID, RoleID: wanted.RoleID, Reason: wanted.Reason, ValidUntil: wanted.LastDay, Now: now,
		}); err != nil {
			return err
		}
		if err := queries.AddRequestSteps(ctx, generated.AddRequestStepsParams{RequestID: id, RoleID: wanted.RoleID, Now: now}); err != nil {
			return err
		}
		if err := addEvent(ctx, queries, event{
			at: now, actorID: &requesterID, action: "request.added", objectType: "access_request", objectID: id,
			after: map[string]any{
				"subject_id": wanted.SubjectID, "role_id": wanted.RoleID, "valid_until": wanted.LastDay.Format(time.DateOnly),
			},
		}); err != nil {
			return err
		}
		first, err := openRequest(ctx, queries, generated.AccessRequestsParams{OnlyID: &id}, today)
		if err != nil {
			return err
		}
		return s.tellDeciders(ctx, tx, NoticeRequested, id, first.Step, first.Request)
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

// AccessRequest is a request with everybody who has to do with it.
type AccessRequest struct {
	access.Request
	ID, Reason, Status string
	// Step is the one that the request waits for, or that it ended with. The first is 1, the last is Steps.
	Step, Steps int32
	// WaitsSince is when the request came to its step. Reminded says that a reminder was sent since then.
	WaitsSince                time.Time
	Reminded                  bool
	Subject                   PersonName
	RoleID, ApplicationID     string
	RoleName, ApplicationName Texts
	LastDay, CreatedAt        time.Time
	// ClosedAt is nil as long as the request waits for a decision.
	ClosedAt *time.Time
	// WaitsFor is the person whose decision it waits for. It is nil if it waits for the administrators, or no longer.
	WaitsFor *PersonName
	// Decisions are those about the steps so far.
	Decisions []StepDecision
	// HeldUntil is the last day if the person has the role now, otherwise nil.
	HeldUntil *time.Time
	// Retired says that the application is retired by now, so that the request can only be rejected.
	Retired bool
	// Critical says that whoever approves it has to have signed in a moment ago.
	Critical bool
}

// StepDecision is what somebody has decided about one step.
type StepDecision struct {
	By      PersonName
	Approve bool
	Comment string
	At      time.Time
}

// AccessRequestsOf returns the requests that somebody has made or that are about them, newest first, and whether there are
// more. An empty ID begins with the newest one, otherwise the list goes on after that request.
func (s *Store) AccessRequestsOf(ctx context.Context, personID, after string, most int32) (requests []AccessRequest, more bool, err error) {
	params := generated.AccessRequestsParams{PersonID: &personID, Most: new(int64(most) + 1)}
	if after != "" {
		params.BeforeID = &after
	}
	requests, err = accessRequests(ctx, s.queries, params)
	if len(requests) > int(most) {
		requests, more = requests[:most], true
	}
	return requests, more, err
}

// AccessRequestOf returns one request that somebody has made or that is about them. The error is ErrNoRequest.
func (s *Store) AccessRequestOf(ctx context.Context, personID, id string) (AccessRequest, error) {
	return oneRequest(ctx, s.queries, generated.AccessRequestsParams{PersonID: &personID, OnlyID: &id})
}

// Approval is a request that somebody may decide about.
type Approval struct {
	AccessRequest
	// InPlaceOf is the person who has to decide, if their deputy or an administrator would decide in their place. Otherwise it
	// is nil.
	InPlaceOf *PersonName
	// As says in which capacity they would do so, or is empty.
	As string
	// ExcludedBy are roles that the person has, so that nobody can approve the last step.
	ExcludedBy []ExcludedBy
}

// Approvals returns the open requests that somebody may decide about, oldest first.
func (s *Store) Approvals(ctx context.Context, personID string, administrator bool, today time.Time) ([]Approval, error) {
	requests, err := accessRequests(ctx, s.queries, generated.AccessRequestsParams{OnlyPending: true})
	if err != nil {
		return nil, err
	}
	if err := addDeputies(ctx, s.queries, today, requests); err != nil {
		return nil, err
	}
	people := make([]string, len(requests))
	for i, request := range requests {
		people[i] = request.SubjectID
	}
	excludedBy, err := excludedFor(ctx, s.queries, people...)
	if err != nil {
		return nil, err
	}
	approvals := []Approval{}
	for _, request := range slices.Backward(requests) {
		inPlaceOf, err := request.MayDecide(personID, administrator)
		if err != nil {
			continue
		}
		approval := Approval{AccessRequest: request, ExcludedBy: excludedBy(request.SubjectID, request.RoleID)}
		if inPlaceOf != "" {
			approval.InPlaceOf, approval.As = request.WaitsFor, AsAdministrator
			switch personID {
			case request.Deputy():
				approval.As = AsDeputy
			case request.SecondOwner():
				approval.As = AsOwner
			}
		}
		approvals = append(approvals, approval)
	}
	return approvals, nil
}

func oneRequest(ctx context.Context, queries *generated.Queries, params generated.AccessRequestsParams) (AccessRequest, error) {
	requests, err := accessRequests(ctx, queries, params)
	if err == nil && len(requests) == 0 {
		err = ErrNoRequest
	}
	if err != nil {
		return AccessRequest{}, err
	}
	return requests[0], nil
}

// openRequest is oneRequest with the deputies of today.
func openRequest(ctx context.Context, queries *generated.Queries, params generated.AccessRequestsParams, today time.Time) (AccessRequest, error) {
	request, err := oneRequest(ctx, queries, params)
	if err != nil {
		return AccessRequest{}, err
	}
	requests := []AccessRequest{request}
	if err := addDeputies(ctx, queries, today, requests); err != nil {
		return AccessRequest{}, err
	}
	return requests[0], nil
}

func accessRequests(ctx context.Context, queries *generated.Queries, params generated.AccessRequestsParams) ([]AccessRequest, error) {
	rows, err := queries.AccessRequests(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list the requests: %w", err)
	}
	requests := make([]AccessRequest, len(rows))
	for i, row := range rows {
		request := AccessRequest{
			Request: access.Request{
				RequesterID: row.RequesterID, SubjectID: row.SubjectID, ApproverKind: row.ApproverKind,
				Manager: approver(row.ManagerID, row.ManagerActive), Owner: approver(row.OwnerID, row.OwnerActive),
				Chosen: approver(row.ChosenID, row.ChosenActive), PassedOn: row.PassedOn,
			},
			ID: row.ID, Reason: row.Reason, Status: row.Status,
			Subject: PersonName{ID: row.SubjectID, DisplayName: row.SubjectName, Username: row.SubjectUsername},
			RoleID:  row.RoleID, ApplicationID: row.ApplicationID, RoleName: row.RoleName, ApplicationName: row.ApplicationName,
			LastDay: row.ValidUntil, CreatedAt: row.CreatedAt, ClosedAt: row.ClosedAt,
			Step: row.Step, Steps: row.Steps, WaitsSince: row.WaitsSince, Reminded: row.Reminded, HeldUntil: row.HeldUntil, Retired: row.ApplicationStatus != ApplicationActive, Critical: row.Critical,
		}
		if row.Status == RequestPending {
			decider := request.Decider()
			for _, one := range []*PersonName{
				personName(row.ManagerID, row.ManagerName, row.ManagerUsername),
				personName(row.OwnerID, row.OwnerName, row.OwnerUsername),
				personName(row.ChosenID, row.ChosenName, row.ChosenUsername),
			} {
				if one != nil && one.ID == decider {
					request.WaitsFor = one
				}
			}
		}
		requests[i] = request
	}
	return requests, addDecisions(ctx, queries, requests)
}

func addDecisions(ctx context.Context, queries *generated.Queries, requests []AccessRequest) error {
	ids, at := make([]string, len(requests)), map[string]int{}
	for i, request := range requests {
		ids[i], at[request.ID] = request.ID, i
	}
	rows, err := queries.DecisionsAbout(ctx, ids)
	if err != nil {
		return fmt.Errorf("list the decisions about requests: %w", err)
	}
	for _, row := range rows {
		request := &requests[at[row.RequestID]]
		if request.Status == RequestPending && row.Position >= request.Step {
			continue // Somebody has decided since the requests were read.
		}
		request.Decisions = append(request.Decisions, StepDecision{
			By:      PersonName{ID: row.ApproverID, DisplayName: row.ApproverName, Username: row.ApproverUsername},
			Approve: row.Result == "approve", Comment: row.Comment, At: row.DecidedAt,
		})
	}
	return nil
}

func personName(id, name, username *string) *PersonName {
	if id == nil {
		return nil
	}
	return &PersonName{ID: *id, DisplayName: *name, Username: *username}
}

// Decision is what somebody decides about a request.
type Decision struct {
	RequestID string
	// Step is the one that the person has seen. Otherwise a second click would decide about the next step too, if that one
	// waits for the same person.
	Step    int32
	Approve bool
	Comment string
	// SignedInAt is when the person last proved who they are.
	SignedInAt time.Time
}

// Decide approves or rejects a request in one of its steps. A rejection closes it. After an approval it waits for the next
// step, and the last one gives the person the role: the assignment, the entries in the log and the job that passes it on
// belong together. The errors are ErrNoRequest, also for somebody who has nothing to decide there, ErrRequestClosed,
// ErrAlreadyHeld, access.ErrStepDecided, access.ErrSelfApproval, access.ErrExcluded, access.ErrNotRequestable if the application is retired by
// now, access.ErrOver, and access.ErrNotFresh.
func (s *Store) Decide(ctx context.Context, wanted Decision, actorID string, today, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := queries.LockSubject(ctx, wanted.RequestID); err != nil {
			return err
		}
		// Another decision, or whoever takes the request back, waits.
		if _, err := queries.LockAccessRequest(ctx, wanted.RequestID); errors.Is(err, pgx.ErrNoRows) {
			return ErrNoRequest
		} else if err != nil {
			return err
		}
		administrator, err := queries.IsAdministrator(ctx, actorID)
		if err != nil {
			return err
		}
		request, err := openRequest(ctx, queries, generated.AccessRequestsParams{OnlyID: &wanted.RequestID}, today)
		if err != nil {
			return err
		}
		inPlaceOf, err := request.MayDecide(actorID, administrator)
		switch {
		case errors.Is(err, access.ErrNotApprover) && wanted.Step < request.Step:
			return wasFaster(ctx, queries, request, wanted.Step, actorID, administrator, today)
		case errors.Is(err, access.ErrNotApprover):
			return ErrNoRequest
		case err != nil:
			return err
		case request.Status != RequestPending:
			return ErrRequestClosed
		case request.Step != wanted.Step:
			return access.ErrStepDecided
		}
		if wanted.Approve {
			if err := canStillBeApproved(request, today); err != nil {
				return err
			}
			if request.Critical && !access.Fresh(wanted.SignedInAt, now) {
				return access.ErrNotFresh
			}
		}
		entry := event{
			at: now, actorID: &actorID, action: "request.rejected", objectType: "access_request", objectID: request.ID,
			after: map[string]any{"subject_id": request.SubjectID, "role_id": request.RoleID},
		}
		if inPlaceOf != "" {
			entry.after["in_place_of"] = inPlaceOf
		}
		if request.Steps > 1 {
			entry.after["step"] = request.Step
		}
		result, status := "reject", RequestRejected
		switch {
		case wanted.Approve && request.Step < request.Steps:
			result, status, entry.action = "approve", RequestPending, "request.step_approved"
		case wanted.Approve:
			result, status, entry.action = "approve", RequestApproved, "request.approved"
		}
		if err := queries.AddDecision(ctx, generated.AddDecisionParams{
			RequestID: request.ID, Position: request.Step, ApproverID: actorID, Result: result, Comment: wanted.Comment, Now: now,
		}); err != nil {
			return err
		}
		if err := addEvent(ctx, queries, entry); err != nil {
			return err
		}
		if status == RequestPending {
			next, err := openRequest(ctx, queries, generated.AccessRequestsParams{OnlyID: &request.ID}, today)
			if err != nil {
				return err
			}
			return s.tellDeciders(ctx, tx, NoticeRequested, next.ID, next.Step, next.Request)
		}
		if err := queries.CloseAccessRequest(ctx, generated.CloseAccessRequestParams{ID: request.ID, Status: status, Now: now}); err != nil {
			return err
		}
		if err := s.addJob(ctx, tx, NoticeJob{Notice: NoticeDecided, RequestID: request.ID, PersonID: request.RequesterID}); err != nil {
			return err
		}
		if !wanted.Approve {
			return nil
		}
		excludedBy, err := excludedFor(ctx, queries, request.SubjectID)
		if err != nil {
			return err
		}
		if len(excludedBy(request.SubjectID, request.RoleID)) > 0 {
			return access.ErrExcluded
		}
		return s.assign(ctx, tx, request, actorID, now)
	})
	if violates(err, "assignment_active") {
		return ErrAlreadyHeld
	}
	if err != nil {
		return fmt.Errorf("decide about a request: %w", err)
	}
	return nil
}

// wasFaster is for somebody who decides about a step that is over. Whoever had to decide there hears that it is decided, and
// everybody else only that there is nothing for them.
func wasFaster(
	ctx context.Context, queries *generated.Queries, request AccessRequest, step int32, actorID string, administrator bool, today time.Time,
) error {
	earlier, err := openRequest(ctx, queries, generated.AccessRequestsParams{OnlyID: &request.ID, AtStep: &step}, today)
	if err != nil {
		return err
	}
	if _, err := earlier.MayDecide(actorID, administrator); err != nil {
		return ErrNoRequest
	}
	if request.Status != RequestPending {
		return ErrRequestClosed
	}
	return access.ErrStepDecided
}

func canStillBeApproved(request AccessRequest, today time.Time) error {
	if request.Retired {
		return access.ErrNotRequestable
	}
	if request.LastDay.Before(today) {
		return access.ErrOver
	}
	return nil
}

// assign gives somebody what was approved.
func (s *Store) assign(ctx context.Context, tx pgx.Tx, request AccessRequest, actorID string, now time.Time) error {
	queries := s.queries.WithTx(tx)
	extended, err := queries.EndExtended(ctx, generated.EndExtendedParams{
		PersonID: request.SubjectID, RoleID: request.RoleID, ValidUntil: request.LastDay, Now: now,
	})
	if err != nil {
		return err
	}
	// The person keeps the role, so nothing takes it away in the application.
	for _, earlier := range extended {
		if err := addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "access.ended", objectType: "assignment", objectID: earlier,
			after: map[string]any{"person_id": request.SubjectID, "role_id": request.RoleID, "reason": "extended"},
		}); err != nil {
			return err
		}
	}
	id, err := queries.AddAssignment(ctx, generated.AddAssignmentParams{
		PersonID: request.SubjectID, RoleID: request.RoleID, RequestID: request.ID, ValidUntil: request.LastDay, Now: now,
	})
	if err != nil {
		return err
	}
	if err := addEvent(ctx, queries, event{
		at: now, actorID: &actorID, action: "access.granted", objectType: "assignment", objectID: id,
		after: map[string]any{
			"person_id": request.SubjectID, "role_id": request.RoleID, "request_id": request.ID, "valid_until": request.LastDay.Format(time.DateOnly),
		},
	}); err != nil {
		return err
	}
	return s.passOnAccess(ctx, tx, id, request.SubjectID, request.RoleID, true, len(extended) > 0, now)
}

// Assignment is a role that somebody has.
type Assignment struct {
	ID, RoleID, ApplicationID string
	RoleName, ApplicationName Texts
	URL                       string
	Since, LastDay            time.Time
	// Ready says whether the sign-in engine knows it, so that the application lets the person in.
	Ready bool
	// Retired says that the application is not in use any more. Nobody gets in, unless people set the access up there (Manual).
	Retired, Manual bool
	// Requestable says whether people can ask for the role now, MaxDays for how long (nil if there is no limit), and Pending
	// whether the person has asked for more already. Excluded says that they have another role too that excludes this one.
	Requestable, Pending, Excluded bool
	MaxDays                        *int32
}

// AssignmentsOf returns the roles that somebody has now, by application.
func (s *Store) AssignmentsOf(ctx context.Context, personID string) ([]Assignment, error) {
	rows, err := s.queries.AssignmentsOf(ctx, personID)
	if err != nil {
		return nil, fmt.Errorf("list the access of a person: %w", err)
	}
	assignments := make([]Assignment, len(rows))
	for i, row := range rows {
		assignments[i] = Assignment{
			ID: row.ID, RoleID: row.RoleID, ApplicationID: row.ApplicationID, RoleName: row.RoleName, ApplicationName: row.ApplicationName,
			URL: row.ApplicationUrl, Since: row.ValidFrom, LastDay: row.ValidUntil, Ready: row.Ready,
			Retired: row.ApplicationStatus != ApplicationActive, Manual: row.Connection == ConnectionManual, Requestable: row.Requestable, Pending: row.Pending, Excluded: row.Excluded, MaxDays: row.MaxDays,
		}
	}
	return assignments, nil
}

// Membership is what the sign-in engine should know about a person and a role.
type Membership struct {
	KeycloakUserID, ApplicationKey, RoleKey string
	// AssignmentID is empty if the person does not have the role.
	AssignmentID string
	// OpenItems are the work items that are done as soon as the sign-in engine knows this.
	OpenItems []string
}

// Membership returns whether somebody has a role now.
func (s *Store) Membership(ctx context.Context, personID, roleID string) (Membership, error) {
	row, err := s.queries.Membership(ctx, generated.MembershipParams{PersonID: personID, RoleID: roleID})
	if err != nil {
		return Membership{}, fmt.Errorf("read whether somebody has a role: %w", err)
	}
	membership := Membership{KeycloakUserID: row.KeycloakUserID, ApplicationKey: row.ApplicationKey, RoleKey: row.RoleKey, OpenItems: row.OpenItems}
	if row.AssignmentID != nil {
		membership.AssignmentID = *row.AssignmentID
	}
	return membership, nil
}

// ArePassedOn notes that the sign-in engine knows what these work items are about.
func (s *Store) ArePassedOn(ctx context.Context, workItems []string, now time.Time) error {
	if err := s.queries.FinishWorkItems(ctx, generated.FinishWorkItemsParams{Ids: workItems, Now: now}); err != nil {
		return fmt.Errorf("note what the sign-in engine knows: %w", err)
	}
	return nil
}

// So many assignments end in one transaction.
const expireAtOnce = 100

// Expire ends every access whose last day has passed, and closes the requests that nobody can approve any more for the same
// reason. The end, its entry in the log and the job that passes it on belong together.
func (s *Store) Expire(ctx context.Context, today, now time.Time) error {
	for ended := expireAtOnce; ended == expireAtOnce; {
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			queries := s.queries.WithTx(tx)
			expired, err := queries.EndExpired(ctx, generated.EndExpiredParams{Today: today, Now: now, Most: expireAtOnce})
			if err != nil {
				return err
			}
			ended = len(expired)
			for _, assignment := range expired {
				if err := s.passOnEnd(ctx, tx, endOf{assignment.ID, assignment.PersonID, assignment.RoleID, "expired", ""}, nil, now); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("end what has expired: %w", err)
		}
	}
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		requests, err := queries.CancelRequestsThatAreOver(ctx, generated.CancelRequestsThatAreOverParams{Today: today, Now: now})
		if err != nil {
			return err
		}
		for _, request := range requests {
			if err := addEvent(ctx, queries, cancelled(request.ID, request.SubjectID, request.RoleID, nil, now)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("close the requests that are over: %w", err)
	}
	return nil
}

// endOf is an access that has just ended, and why.
//
// inPlaceOf is the person who should have decided about it, if somebody else did, or empty.
type endOf struct{ assignmentID, personID, roleID, reason, inPlaceOf string }

// passOnEnd notes the end of an access and passes it on. The actor is nil if it is the portal itself.
func (s *Store) passOnEnd(ctx context.Context, tx pgx.Tx, end endOf, actorID *string, now time.Time) error {
	queries := s.queries.WithTx(tx)
	entry := event{
		at: now, actorID: actorID, action: "access.ended", objectType: "assignment", objectID: end.assignmentID,
		after: map[string]any{"person_id": end.personID, "role_id": end.roleID, "reason": end.reason},
	}
	if end.inPlaceOf != "" {
		entry.after["in_place_of"] = end.inPlaceOf
	}
	if err := addEvent(ctx, queries, entry); err != nil {
		return err
	}
	return s.passOnAccess(ctx, tx, end.assignmentID, end.personID, end.roleID, false, false, now)
}

// CancelAccessRequest takes a request back, as long as it waits for a decision. Only whoever has made it can do that.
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
		return addEvent(ctx, queries, cancelled(id, request.SubjectID, request.RoleID, &actorID, now))
	})
	if err != nil {
		return fmt.Errorf("cancel a request: %w", err)
	}
	return nil
}

func cancelled(id, subjectID, roleID string, actorID *string, now time.Time) event {
	return event{
		at: now, actorID: actorID, action: "request.cancelled", objectType: "access_request", objectID: id,
		after: map[string]any{"subject_id": subjectID, "role_id": roleID},
	}
}
