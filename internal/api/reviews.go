package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store"
)

// OpenReview is exported because its name becomes the name of the type in the client.
type OpenReview struct {
	ID      string `json:"id"`
	LastDay string `json:"lastDay" format:"date" doc:"What nobody has confirmed by then ends"`
}

// ReviewSummary is exported for the same reason.
type ReviewSummary struct {
	ID          string      `json:"id"`
	Application Named       `json:"application"`
	Owner       *PersonName `json:"owner,omitempty" doc:"Who has to decide. Missing if the administrators do, because the application has no owner who could."`
	FirstDay    string      `json:"firstDay" format:"date"`
	LastDay     string      `json:"lastDay" format:"date" doc:"What nobody has confirmed by then ends"`
	Closed      bool        `json:"closed"`
	Total       int         `json:"total" doc:"How many accesses are reviewed"`
	Decided     int         `json:"decided" doc:"How many of them are settled"`
	Waiting     int         `json:"waiting" doc:"About how many the person who is signed in can still decide"`
}

// ReviewList is exported for the same reason.
type ReviewList struct {
	Today   string          `json:"today" format:"date" doc:"The day in the time zone of the organization"`
	Reviews []ReviewSummary `json:"reviews" nullable:"false"`
}

// ReviewItem is exported for the same reason.
type ReviewItem struct {
	AssignmentID string      `json:"assignmentId"`
	Person       PersonName  `json:"person"`
	Role         Named       `json:"role"`
	Since        time.Time   `json:"since"`
	LastDay      string      `json:"lastDay" format:"date"`
	MayDecide    bool        `json:"mayDecide" doc:"False for the own access, and for a deputy about the access of the owner"`
	Result       string      `json:"result,omitempty" enum:"keep,remove" doc:"Missing as long as nobody has decided"`
	By           *PersonName `json:"by,omitempty" doc:"Who decided. Missing if nobody did so in time."`
	DecidedAt    *time.Time  `json:"decidedAt,omitempty"`
}

// ReviewDetails is exported for the same reason.
type ReviewDetails struct {
	ReviewSummary
	Today string       `json:"today" format:"date" doc:"The day in the time zone of the organization"`
	Items []ReviewItem `json:"items" nullable:"false" doc:"By the name of the person"`
}

// ReviewDecision is exported for the same reason.
type ReviewDecision struct {
	Result string `json:"result" enum:"keep,remove" doc:"Access that is removed ends at once"`
}

type (
	reviewsOutput struct{ Body ReviewList }
	reviewInput   struct {
		ID string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	}
	reviewOutput        struct{ Body ReviewDetails }
	reviewDecisionInput struct {
		ID           string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		AssignmentID string `path:"assignmentId" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body         ReviewDecision
	}
)

func (s *server) registerReviews() {
	register(s, operation{
		id: "list-reviews", method: http.MethodGet, path: "/reviews", summary: "The open reviews in which the person who is signed in may decide",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*reviewsOutput, error) {
		current := currentSession(ctx)
		return s.access.reviews(ctx, current.personID, current.administrator)
	})
	register(s, operation{
		id: "get-review", method: http.MethodGet, path: "/reviews/{id}",
		summary:    "A review in which the person who is signed in may decide, or could have",
		permission: permissionSignedIn, errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, input *reviewInput) (*reviewOutput, error) {
		current := currentSession(ctx)
		return s.access.review(ctx, current.personID, current.administrator, input.ID)
	})
	register(s, operation{
		id: "decide-review", method: http.MethodPost, path: "/reviews/{id}/items/{assignmentId}/decision",
		summary:    "Keep or remove an access. Nobody decides about their own.",
		permission: permissionSignedIn, status: http.StatusNoContent,
		errors: []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *reviewDecisionInput) (*struct{}, error) {
		now := s.access.now()
		return nil, reviewProblem(s.access.store.DecideReview(
			ctx, input.ID, input.AssignmentID, input.Body.Result, currentSession(ctx).personID, access.Today(now, s.access.zone), now))
	})
	register(s, operation{
		id: "begin-review", method: http.MethodPost, path: "/applications/{id}/reviews",
		summary:    "Review the access to an application now. The next one of the schedule counts from today.",
		permission: permissionAdministrator, status: http.StatusCreated, errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *applicationInput) (*applicationOutput, error) {
		a, now := s.applications, s.applications.now()
		if err := a.store.BeginReview(ctx, input.ID, currentSession(ctx).personID, access.Today(now, a.zone), now); err != nil {
			return nil, reviewProblem(err)
		}
		return a.get(ctx, input.ID)
	})
}

func (a *Access) reviews(ctx context.Context, personID string, administrator bool) (*reviewsOutput, error) {
	today := access.Today(a.now(), a.zone)
	found, err := a.store.Reviews(ctx, personID, administrator, today)
	if err != nil {
		return nil, err
	}
	list := ReviewList{Today: today.Format(time.DateOnly), Reviews: make([]ReviewSummary, len(found))}
	for i, review := range found {
		list.Reviews[i] = describeReview(review, personID, administrator).ReviewSummary
	}
	return &reviewsOutput{Body: list}, nil
}

func (a *Access) review(ctx context.Context, personID string, administrator bool, id string) (*reviewOutput, error) {
	today := access.Today(a.now(), a.zone)
	review, err := a.store.ReviewOf(ctx, personID, administrator, id, today)
	if err != nil {
		return nil, reviewProblem(err)
	}
	details := describeReview(review, personID, administrator)
	details.Today = today.Format(time.DateOnly)
	return &reviewOutput{Body: details}, nil
}

func describeReview(review store.Review, personID string, administrator bool) ReviewDetails {
	details := ReviewDetails{
		ReviewSummary: ReviewSummary{
			ID: review.ID, Application: Named{ID: review.ApplicationID, Name: review.ApplicationName}, Owner: nameOf(review.Owner),
			FirstDay: review.FirstDay.Format(time.DateOnly), LastDay: review.LastDay.Format(time.DateOnly),
			Closed: review.Closed, Total: len(review.Items),
		},
		Items: make([]ReviewItem, len(review.Items)),
	}
	for i, item := range review.Items {
		_, err := item.MayDecide(personID, administrator)
		details.Items[i] = ReviewItem{
			AssignmentID: item.AssignmentID, Person: PersonName(item.Person), Role: Named{ID: item.RoleID, Name: item.RoleName},
			Since: item.Since, LastDay: item.LastDay.Format(time.DateOnly), MayDecide: err == nil,
			Result: item.Result, By: nameOf(item.By), DecidedAt: item.DecidedAt,
		}
		switch {
		case item.Result != "":
			details.Decided++
		case err == nil && !review.Closed:
			details.Waiting++
		}
	}
	return details
}

// reviewProblem says what the rules refuse. Every other error stays as it is.
func reviewProblem(err error) error {
	switch {
	case errors.Is(err, store.ErrNoReview), errors.Is(err, store.ErrNoApplication):
		return fail(codeNotFound)
	case errors.Is(err, store.ErrReviewDecided):
		return fail(codeReviewDecided)
	case errors.Is(err, store.ErrReviewOpen):
		return fail(codeReviewOpen)
	case errors.Is(err, store.ErrNothingToReview):
		return fail(codeNothingToReview)
	case errors.Is(err, access.ErrSelfApproval):
		return fail(codeSelfApproval)
	}
	return err
}

func describeReviews(details *ApplicationDetails, application store.ApplicationDetail) {
	details.ReviewMonths = application.ReviewMonths
	if application.NextReview != nil {
		details.NextReview = application.NextReview.Format(time.DateOnly)
	}
	if application.OpenReview != nil {
		details.OpenReview = &OpenReview{ID: *application.OpenReview, LastDay: application.ReviewUntil.Format(time.DateOnly)}
	}
}
