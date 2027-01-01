package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/aafeher/gopura/internal/store"
)

// Difference is exported because its name becomes the name of the type in the client.
type Difference struct {
	ID          string      `json:"id"`
	Kind        string      `json:"kind" enum:"extra,missing" doc:"Extra is a role that nobody has approved. Missing is one that is approved, and that the person does not have."`
	Since       time.Time   `json:"since" doc:"When a check found it first"`
	Person      *PersonName `json:"person,omitempty" doc:"Missing if the portal does not know the account"`
	Account     string      `json:"account" doc:"The user name in the sign-in engine"`
	Application Named       `json:"application"`
	Role        *Named      `json:"role,omitempty" doc:"Missing if the portal does not know the role"`
	RoleKey     string      `json:"roleKey"`
}

// DifferenceList is exported for the same reason.
type DifferenceList struct {
	Differences []Difference `json:"differences" nullable:"false" doc:"The oldest first"`
}

type (
	differencesOutput struct{ Body DifferenceList }
	differenceInput   struct {
		ID string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	}
)

func (s *server) registerDrift() {
	register(s, operation{
		id: "list-differences", method: http.MethodGet, path: "/differences", summary: "Where the access that people really have differs from what is approved",
		permission: permissionAdministrator,
	}, func(ctx context.Context, _ *struct{}) (*differencesOutput, error) { return s.access.differences(ctx) })
	register(s, operation{
		id: "correct-difference", method: http.MethodPost, path: "/differences/{id}/correction",
		summary:    "Give the person what is approved, or take away what is not. If that does not help, the next check finds it again.",
		permission: permissionAdministrator, status: http.StatusNoContent, errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, input *differenceInput) (*struct{}, error) {
		err := s.access.store.CorrectDrift(ctx, input.ID, currentSession(ctx).personID, s.access.now())
		if errors.Is(err, store.ErrNoDrift) {
			return nil, fail(codeNotFound)
		}
		return nil, err
	})
}

func (a *Access) differences(ctx context.Context) (*differencesOutput, error) {
	found, err := a.store.Drift(ctx)
	if err != nil {
		return nil, err
	}
	list := DifferenceList{Differences: make([]Difference, len(found))}
	for i, one := range found {
		list.Differences[i] = Difference{
			ID: one.ID, Kind: one.Kind, Since: one.Since, Person: nameOf(one.Person), Account: one.AccountName,
			Application: Named{ID: one.ApplicationID, Name: Texts(one.ApplicationName)}, RoleKey: one.RoleKey,
		}
		if one.RoleID != nil {
			list.Differences[i].Role = &Named{ID: *one.RoleID, Name: Texts(one.RoleName)}
		}
	}
	return &differencesOutput{Body: list}, nil
}
