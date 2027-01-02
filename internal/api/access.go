package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store"
)

const maxReason = 1000

// Access answers what people ask for, and what they get.
type Access struct {
	store *store.Store
	// zone says when a day ends.
	zone *time.Location
	now  func() time.Time
}

// NewAccess returns the requests in the database. The zone is the one of the organization.
func NewAccess(db *store.Store, zone *time.Location) *Access {
	return &Access{store: db, zone: zone, now: time.Now}
}

// Named is exported because its name becomes the name of the type in the client.
type Named struct {
	ID   string `json:"id"`
	Name Texts  `json:"name"`
}

// RoleName is exported for the same reason.
type RoleName struct {
	Named
	Application Named `json:"application"`
}

// ExcludedBy is exported for the same reason.
type ExcludedBy struct {
	Role   RoleName `json:"role" doc:"A role that the person has"`
	Reason string   `json:"reason" doc:"Why nobody may have both, as an administrator has written it"`
}

// RequestableRole is exported for the same reason.
type RequestableRole struct {
	Named
	Description Texts        `json:"description" doc:"Empty if there is none"`
	FirstDay    string       `json:"firstDay" format:"date" doc:"The earliest last day that somebody can ask for today: with heldUntil the day after it. If it is later than latestDay, nobody can ask for more today."`
	LatestDay   string       `json:"latestDay" format:"date" doc:"The latest last day that somebody can ask for today"`
	PendingID   string       `json:"pendingId,omitempty" doc:"The request of the person that waits for a decision, if there is one"`
	HeldUntil   string       `json:"heldUntil,omitempty" format:"date" doc:"The last day, if the person has the role now"`
	ExcludedBy  []ExcludedBy `json:"excludedBy" nullable:"false" doc:"Roles of the person because of which they cannot ask for this one"`
}

// RequestableApplication is exported for the same reason.
type RequestableApplication struct {
	Named
	Key         string            `json:"key"`
	Description Texts             `json:"description" doc:"Empty if there is none"`
	Roles       []RequestableRole `json:"roles" nullable:"false" doc:"In the order in which they were added"`
}

// Catalog is exported for the same reason.
type Catalog struct {
	Today        string                   `json:"today" format:"date" doc:"The day that it is for the organization"`
	Applications []RequestableApplication `json:"applications" nullable:"false" doc:"Those with a role that can be requested, by key"`
}

// NewAccessRequest is exported for the same reason.
type NewAccessRequest struct {
	RoleID  string `json:"roleId" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	Reason  string `json:"reason" minLength:"1" maxLength:"1000" doc:"For whoever decides"`
	LastDay string `json:"lastDay" format:"date" doc:"The access ends when this day ends for the organization"`
}

// AccessRequest is exported for the same reason.
type AccessRequest struct {
	ID          string      `json:"id"`
	Application Named       `json:"application"`
	Role        Named       `json:"role"`
	Reason      string      `json:"reason"`
	LastDay     string      `json:"lastDay" format:"date"`
	Status      string      `json:"status" enum:"pending,approved,rejected,cancelled"`
	CreatedAt   time.Time   `json:"createdAt"`
	ClosedAt    *time.Time  `json:"closedAt,omitempty" doc:"Missing as long as it waits for a decision"`
	WaitsFor    *PersonName `json:"waitsFor,omitempty" doc:"Who has to decide. Missing if these are the administrators, or if it is closed."`
	PassedOn    bool        `json:"passedOn" doc:"Nobody has decided for a week, so the owner of the application and the administrators were asked too"`
	Progress
}

// Progress is exported for the same reason.
type Progress struct {
	Step      int32          `json:"step" doc:"The step that it waits for, or that it ended with. The first one is 1."`
	Steps     int32          `json:"steps" doc:"How many steps there are"`
	Decisions []StepDecision `json:"decisions" nullable:"false" doc:"What was decided so far, one for each step"`
}

// StepDecision is exported for the same reason.
type StepDecision struct {
	By      PersonName `json:"by"`
	Result  string     `json:"result" enum:"approve,reject"`
	Comment string     `json:"comment,omitempty" doc:"What that person wrote"`
	At      time.Time  `json:"at"`
}

// AccessRequestPage is exported for the same reason.
type AccessRequestPage struct {
	Requests []AccessRequest `json:"requests" nullable:"false"`
	Next     string          `json:"next,omitempty" doc:"The cursor of the next page. Missing on the last one."`
}

// Approval is exported for the same reason.
type Approval struct {
	ID          string       `json:"id"`
	Person      PersonName   `json:"person" doc:"Who would get the role"`
	Application Named        `json:"application"`
	Role        Named        `json:"role"`
	Reason      string       `json:"reason"`
	LastDay     string       `json:"lastDay" format:"date"`
	CreatedAt   time.Time    `json:"createdAt"`
	HeldUntil   string       `json:"heldUntil,omitempty" format:"date" doc:"The last day, if the person has the role now and asks for more time"`
	Retired     bool         `json:"retired" doc:"The application is retired by now, so the request can only be rejected"`
	ExcludedBy  []ExcludedBy `json:"excludedBy" nullable:"false" doc:"Roles of the person because of which nobody can approve the last step"`
	SignInAgain bool         `json:"signInAgain" doc:"The role is critical, and the last sign-in of the person who asks is too long ago to approve the request"`
	InPlaceOf   *PersonName  `json:"inPlaceOf,omitempty" doc:"Who has to decide. Only there if somebody else would decide in the place of that person."`
	As          string       `json:"as,omitempty" enum:"deputy,owner,administrator" doc:"Why the person who asks may decide in the place of inPlaceOf. As the owner of the application only after a week without a decision."`
	Progress
}

// ApprovalList is exported for the same reason.
type ApprovalList struct {
	Today     string     `json:"today" format:"date" doc:"The day that it is for the organization. A request whose last day is over can only be rejected."`
	Approvals []Approval `json:"approvals" nullable:"false"`
}

// Decision is exported for the same reason.
type Decision struct {
	Step    int32  `json:"step" minimum:"1" doc:"The one that was shown. If somebody has decided about it since, the decision is refused."`
	Result  string `json:"result" enum:"approve,reject"`
	Comment string `json:"comment,omitempty" maxLength:"1000" doc:"For whoever has asked. Required for a rejection."`
}

// Assignment is exported for the same reason.
type Assignment struct {
	ID          string    `json:"id"`
	Application Named     `json:"application"`
	URL         string    `json:"url" doc:"Where to open the application"`
	Role        Named     `json:"role"`
	Since       time.Time `json:"since"`
	LastDay     string    `json:"lastDay" format:"date"`
	Status      string    `json:"status" enum:"active,settingUp,retired" doc:"Only with active the application lets the person in. With settingUp the role is not there yet, with retired nobody gets into the application. Whoever has a role that is set up by hand keeps it when the application is retired."`
	Extendable  bool      `json:"extendable" doc:"The person can ask for more time today"`
}

// AssignmentList is exported for the same reason.
type AssignmentList struct {
	Today       string       `json:"today" format:"date" doc:"The day that it is for the organization"`
	Assignments []Assignment `json:"assignments" nullable:"false"`
}

type (
	approvalsOutput struct{ Body ApprovalList }
	decisionInput   struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body Decision
	}
	assignmentsOutput   struct{ Body AssignmentList }
	catalogOutput       struct{ Body Catalog }
	newAccessRequest    struct{ Body NewAccessRequest }
	accessRequestOutput struct{ Body AccessRequest }
	accessRequestsInput struct {
		Cursor string `query:"cursor" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Limit  int32  `query:"limit" minimum:"1" maximum:"100" default:"50"`
	}
	accessRequestsOutput struct{ Body AccessRequestPage }
	accessRequestInput   struct {
		ID string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	}
)

func (s *server) registerAccess() {
	register(s, operation{
		id: "list-requestable-roles", method: http.MethodGet, path: "/requestable-roles", summary: "The roles that people can ask for, by application",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*catalogOutput, error) {
		return s.access.catalog(ctx, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "list-access-requests", method: http.MethodGet, path: "/access-requests", summary: "The own requests, newest first",
		permission: permissionSignedIn,
	}, func(ctx context.Context, input *accessRequestsInput) (*accessRequestsOutput, error) {
		return s.access.list(ctx, currentSession(ctx).personID, input)
	})
	register(s, operation{
		id: "add-access-request", method: http.MethodPost, path: "/access-requests", summary: "Ask for a role",
		permission: permissionSignedIn, status: http.StatusCreated, errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *newAccessRequest) (*accessRequestOutput, error) {
		return s.access.add(ctx, currentSession(ctx).personID, input.Body)
	})
	register(s, operation{
		id: "cancel-access-request", method: http.MethodPost, path: "/access-requests/{id}/cancellation",
		summary:    "Take an own request back, as long as it waits for a decision",
		permission: permissionSignedIn, errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *accessRequestInput) (*accessRequestOutput, error) {
		return s.access.cancel(ctx, currentSession(ctx).personID, input.ID)
	})
}

func (s *server) registerDecisions() {
	register(s, operation{
		id: "list-approvals", method: http.MethodGet, path: "/approvals", summary: "The open requests that the person may decide about, oldest first",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*approvalsOutput, error) {
		session := currentSession(ctx)
		return s.access.approvals(ctx, session)
	})
	register(s, operation{
		id: "decide-access-request", method: http.MethodPost, path: "/access-requests/{id}/decision", summary: "Approve or reject a request",
		permission: permissionSignedIn, status: http.StatusNoContent, errors: []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *decisionInput) (*struct{}, error) {
		return nil, s.access.decide(ctx, currentSession(ctx), input.ID, input.Body)
	})
	register(s, operation{
		id: "list-own-access", method: http.MethodGet, path: "/assignments", summary: "The roles that the person has now, by application",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*assignmentsOutput, error) {
		return s.access.assignments(ctx, currentSession(ctx).personID)
	})
}

func (a *Access) approvals(ctx context.Context, session *session) (*approvalsOutput, error) {
	now := a.now()
	today := access.Today(now, a.zone)
	waiting, err := a.store.Approvals(ctx, session.personID, session.administrator, today)
	if err != nil {
		return nil, err
	}
	list := ApprovalList{Today: today.Format(time.DateOnly), Approvals: make([]Approval, len(waiting))}
	for i, request := range waiting {
		list.Approvals[i] = Approval{
			ID: request.ID, Person: PersonName(request.Subject), Application: Named{ID: request.ApplicationID, Name: request.ApplicationName},
			Role: Named{ID: request.RoleID, Name: request.RoleName}, Reason: request.Reason, LastDay: request.LastDay.Format(time.DateOnly),
			CreatedAt: request.CreatedAt, Retired: request.Retired, ExcludedBy: excludedBy(request.ExcludedBy),
			SignInAgain: request.Critical && !access.Fresh(session.signedInAt, now),
			InPlaceOf:   nameOf(request.InPlaceOf), As: request.As, Progress: progressOf(request.AccessRequest),
		}
		if request.HeldUntil != nil {
			list.Approvals[i].HeldUntil = request.HeldUntil.Format(time.DateOnly)
		}
	}
	return &approvalsOutput{Body: list}, nil
}

func (a *Access) decide(ctx context.Context, session *session, id string, wanted Decision) error {
	comment := strings.TrimSpace(wanted.Comment)
	if !isLongText(comment) || comment == "" && wanted.Result == "reject" {
		return invalid("body.comment")
	}
	now := a.now()
	err := a.store.Decide(ctx, store.Decision{
		RequestID: id, Step: wanted.Step, Approve: wanted.Result == "approve", Comment: comment,
		SignedInAt: session.signedInAt,
	}, session.personID, access.Today(now, a.zone), now)
	if errors.Is(err, access.ErrOver) {
		return fail(codeOver)
	}
	return accessProblem(err)
}

func (a *Access) assignments(ctx context.Context, personID string) (*assignmentsOutput, error) {
	held, err := a.store.AssignmentsOf(ctx, personID)
	if err != nil {
		return nil, err
	}
	today := access.Today(a.now(), a.zone)
	list := AssignmentList{Today: today.Format(time.DateOnly), Assignments: make([]Assignment, len(held))}
	for i, one := range held {
		list.Assignments[i] = Assignment{
			ID: one.ID, Application: Named{ID: one.ApplicationID, Name: one.ApplicationName}, URL: one.URL,
			Role: Named{ID: one.RoleID, Name: one.RoleName}, Since: one.Since, LastDay: one.LastDay.Format(time.DateOnly), Status: assignmentStatus(one),
			Extendable: one.Requestable && !one.Retired && !one.Pending && !one.Excluded && !access.FirstDay(today, &one.LastDay).After(access.LatestDay(today, one.MaxDays)),
		}
	}
	return &assignmentsOutput{Body: list}, nil
}

func assignmentStatus(one store.Assignment) string {
	switch {
	case one.Retired && !one.Manual:
		return "retired"
	case !one.Ready:
		return "settingUp"
	}
	return "active"
}

// isLongText says whether somebody could have typed this in a field with several lines.
func isLongText(text string) bool {
	return utf8.RuneCountInString(text) <= maxReason &&
		!strings.ContainsFunc(text, func(sign rune) bool { return unicode.IsControl(sign) && sign != '\n' && sign != '\t' })
}

func nameOf(person *store.PersonName) *PersonName {
	if person == nil {
		return nil
	}
	return new(PersonName(*person))
}

// catalog returns everything at once: like the applications these are few, and the interface sorts and searches them in the
// language of the reader.
func (a *Access) catalog(ctx context.Context, personID string) (*catalogOutput, error) {
	roles, err := a.store.RequestableRoles(ctx, personID)
	if err != nil {
		return nil, err
	}
	today := access.Today(a.now(), a.zone)
	catalog := Catalog{Today: today.Format(time.DateOnly), Applications: []RequestableApplication{}}
	for _, role := range roles {
		last := len(catalog.Applications) - 1
		if last < 0 || catalog.Applications[last].ID != role.Application.ID {
			catalog.Applications = append(catalog.Applications, RequestableApplication{
				Named: Named{ID: role.Application.ID, Name: role.Application.Name}, Key: role.Application.Key, Description: role.Application.Description,
			})
			last++
		}
		requestable := RequestableRole{
			Named: Named{ID: role.ID, Name: role.Name}, Description: role.Description,
			FirstDay:  access.FirstDay(today, role.HeldUntil).Format(time.DateOnly),
			LatestDay: access.LatestDay(today, role.MaxDays).Format(time.DateOnly), PendingID: role.PendingID,
			ExcludedBy: excludedBy(role.ExcludedBy),
		}
		if role.HeldUntil != nil {
			requestable.HeldUntil = role.HeldUntil.Format(time.DateOnly)
		}
		catalog.Applications[last].Roles = append(catalog.Applications[last].Roles, requestable)
	}
	return &catalogOutput{Body: catalog}, nil
}

func (a *Access) list(ctx context.Context, personID string, input *accessRequestsInput) (*accessRequestsOutput, error) {
	requests, more, err := a.store.AccessRequestsOf(ctx, personID, input.Cursor, input.Limit)
	if err != nil {
		return nil, err
	}
	page := AccessRequestPage{Requests: make([]AccessRequest, len(requests))}
	for i, request := range requests {
		page.Requests[i] = describeRequest(request)
	}
	if more {
		page.Next = requests[len(requests)-1].ID
	}
	return &accessRequestsOutput{Body: page}, nil
}

func (a *Access) add(ctx context.Context, personID string, wanted NewAccessRequest) (*accessRequestOutput, error) {
	var wrong []string
	reason := strings.TrimSpace(wanted.Reason)
	if reason == "" || !isLongText(reason) {
		wrong = append(wrong, "body.reason")
	}
	lastDay, err := time.Parse(time.DateOnly, wanted.LastDay)
	if err != nil {
		wrong = append(wrong, "body.lastDay")
	}
	if len(wrong) > 0 {
		return nil, invalid(wrong...)
	}
	now := a.now()
	id, err := a.store.AddAccessRequest(ctx, store.NewAccessRequest{
		SubjectID: personID, RoleID: wanted.RoleID, Reason: reason, LastDay: lastDay,
	}, personID, access.Today(now, a.zone), now)
	if err != nil {
		return nil, accessProblem(err)
	}
	return a.get(ctx, personID, id)
}

func (a *Access) get(ctx context.Context, personID, id string) (*accessRequestOutput, error) {
	request, err := a.store.AccessRequestOf(ctx, personID, id)
	if err != nil {
		return nil, accessProblem(err)
	}
	return &accessRequestOutput{Body: describeRequest(request)}, nil
}

func (a *Access) cancel(ctx context.Context, personID, id string) (*accessRequestOutput, error) {
	if err := a.store.CancelAccessRequest(ctx, id, personID, a.now()); err != nil {
		return nil, accessProblem(err)
	}
	return a.get(ctx, personID, id)
}

func describeRequest(request store.AccessRequest) AccessRequest {
	return AccessRequest{
		ID: request.ID, Application: Named{ID: request.ApplicationID, Name: request.ApplicationName},
		Role: Named{ID: request.RoleID, Name: request.RoleName}, Reason: request.Reason, LastDay: request.LastDay.Format(time.DateOnly),
		Status: request.Status, CreatedAt: request.CreatedAt, ClosedAt: request.ClosedAt,
		WaitsFor: nameOf(request.WaitsFor), PassedOn: request.Status == store.RequestPending && request.PassedOn, Progress: progressOf(request),
	}
}

func progressOf(request store.AccessRequest) Progress {
	progress := Progress{Step: request.Step, Steps: request.Steps, Decisions: make([]StepDecision, len(request.Decisions))}
	for i, decision := range request.Decisions {
		progress.Decisions[i] = StepDecision{By: PersonName(decision.By), Result: "reject", Comment: decision.Comment, At: decision.At}
		if decision.Approve {
			progress.Decisions[i].Result = "approve"
		}
	}
	return progress
}

// accessProblem says what the rules refuse. Every other error stays as it is.
func accessProblem(err error) error {
	switch {
	case errors.Is(err, store.ErrNoRole), errors.Is(err, store.ErrNoRequest):
		return fail(codeNotFound)
	case errors.Is(err, store.ErrAlreadyRequested):
		return fail(codeAlreadyRequested)
	case errors.Is(err, store.ErrAlreadyHeld):
		return fail(codeAlreadyHeld)
	case errors.Is(err, access.ErrExcluded):
		return fail(codeExcluded)
	case errors.Is(err, access.ErrSelfApproval):
		return fail(codeSelfApproval)
	case errors.Is(err, access.ErrNotFresh):
		return fail(codeNotFresh)
	case errors.Is(err, access.ErrStepDecided):
		return fail(codeStepDecided)
	case errors.Is(err, store.ErrRequestClosed):
		return fail(codeRequestClosed)
	case errors.Is(err, access.ErrNotRequestable):
		return fail(codeNotRequestable)
	case errors.Is(err, access.ErrNobodyDecides):
		return fail(codeNobodyDecides)
	case errors.Is(err, access.ErrOver), errors.Is(err, access.ErrTooLong):
		return invalid("body.lastDay")
	}
	return err
}

func roleNameOf(role store.RoleName) RoleName {
	return RoleName{Named: Named{ID: role.ID, Name: role.Name}, Application: Named{ID: role.ApplicationID, Name: role.ApplicationName}}
}

func excludedBy(roles []store.ExcludedBy) []ExcludedBy {
	excluded := make([]ExcludedBy, len(roles))
	for i, one := range roles {
		excluded[i] = ExcludedBy{Role: roleNameOf(one.Role), Reason: one.Reason}
	}
	return excluded
}
