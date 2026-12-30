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

// RequestableRole is exported for the same reason.
type RequestableRole struct {
	Named
	Description Texts  `json:"description" doc:"Empty if there is none"`
	LatestDay   string `json:"latestDay" format:"date" doc:"The latest last day that somebody can ask for today"`
	PendingID   string `json:"pendingId,omitempty" doc:"The request of the person that waits for a decision, if there is one"`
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
}

// AccessRequestPage is exported for the same reason.
type AccessRequestPage struct {
	Requests []AccessRequest `json:"requests" nullable:"false"`
	Next     string          `json:"next,omitempty" doc:"The cursor of the next page. Missing on the last one."`
}

type (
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
		summary:    "Take an own request back, as long as nobody has decided about it",
		permission: permissionSignedIn, errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *accessRequestInput) (*accessRequestOutput, error) {
		return s.access.cancel(ctx, currentSession(ctx).personID, input.ID)
	})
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
		catalog.Applications[last].Roles = append(catalog.Applications[last].Roles, RequestableRole{
			Named: Named{ID: role.ID, Name: role.Name}, Description: role.Description,
			LatestDay: access.LatestDay(today, role.MaxDays).Format(time.DateOnly), PendingID: role.PendingID,
		})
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
	if reason == "" || utf8.RuneCountInString(reason) > maxReason ||
		strings.ContainsFunc(reason, func(sign rune) bool { return unicode.IsControl(sign) && sign != '\n' && sign != '\t' }) {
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
	described := AccessRequest{
		ID: request.ID, Application: Named{ID: request.ApplicationID, Name: request.ApplicationName},
		Role: Named{ID: request.RoleID, Name: request.RoleName}, Reason: request.Reason, LastDay: request.LastDay.Format(time.DateOnly),
		Status: request.Status, CreatedAt: request.CreatedAt, ClosedAt: request.ClosedAt,
	}
	if request.Decider != nil {
		decider := PersonName(*request.Decider)
		described.WaitsFor = &decider
	}
	return described
}

// accessProblem says what the rules refuse. Every other error stays as it is.
func accessProblem(err error) error {
	switch {
	case errors.Is(err, store.ErrNoRole), errors.Is(err, store.ErrNoRequest):
		return fail(codeNotFound)
	case errors.Is(err, store.ErrAlreadyRequested):
		return fail(codeAlreadyRequested)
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
