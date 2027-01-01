package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store"
)

// Deputy is exported because its name becomes the name of the type in the client.
type Deputy struct {
	PersonName
	FirstDay string `json:"firstDay" format:"date"`
	LastDay  string `json:"lastDay" format:"date"`
	Active   bool   `json:"active" doc:"False if the deputy is no longer here, and so decides nothing"`
}

// OwnDeputy is exported for the same reason.
type OwnDeputy struct {
	Today     string `json:"today" format:"date" doc:"The day that it is for the organization, and the earliest first day"`
	LatestDay string `json:"latestDay" format:"date" doc:"The latest last day"`
	// Otherwise whoever has stolen a session could make themselves the deputy, and approve with a fresh sign-in of their own.
	SignInAgain bool    `json:"signInAgain" doc:"Whether a new deputy can be chosen only after a new sign-in, because the last one is too long ago"`
	Deputy      *Deputy `json:"deputy,omitempty" doc:"Missing if there is none, or if the last day is over"`
}

// DeputyChoice is exported for the same reason.
type DeputyChoice struct {
	DeputyID string `json:"deputyId" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	FirstDay string `json:"firstDay" format:"date"`
	LastDay  string `json:"lastDay" format:"date"`
}

// ColleagueList is exported for the same reason.
type ColleagueList struct {
	People []PersonName `json:"people" nullable:"false" doc:"The first ones, by name"`
}

type (
	ownDeputyOutput  struct{ Body OwnDeputy }
	deputyInput      struct{ Body DeputyChoice }
	colleaguesOutput struct{ Body ColleagueList }
	colleaguesInput  struct {
		Search string `query:"search" required:"true" minLength:"2" maxLength:"100" doc:"Every word has to be in the name or the user name"`
	}
)

func (s *server) registerDeputies() {
	register(s, operation{
		id: "get-deputy", method: http.MethodGet, path: "/session/deputy", summary: "Who decides in the place of the person who is signed in",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*ownDeputyOutput, error) {
		return s.access.deputy(ctx, currentSession(ctx))
	})
	register(s, operation{
		id: "choose-deputy", method: http.MethodPut, path: "/session/deputy", summary: "Choose who decides in the own place, instead of an earlier deputy. Needs a fresh sign-in.",
		permission: permissionSignedIn, status: http.StatusNoContent,
	}, func(ctx context.Context, input *deputyInput) (*struct{}, error) {
		return nil, s.access.chooseDeputy(ctx, currentSession(ctx), input.Body)
	})
	register(s, operation{
		id: "end-deputy", method: http.MethodDelete, path: "/session/deputy", summary: "Decide without a deputy again",
		permission: permissionSignedIn, status: http.StatusNoContent,
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		now := s.access.now()
		return nil, s.access.store.EndDeputy(ctx, currentSession(ctx).personID, access.Today(now, s.access.zone), now)
	})
	register(s, operation{
		id: "find-colleagues", method: http.MethodGet, path: "/colleagues", summary: "A few people who could be a deputy, by name",
		permission: permissionSignedIn,
	}, func(ctx context.Context, input *colleaguesInput) (*colleaguesOutput, error) {
		return s.access.colleagues(ctx, currentSession(ctx).personID, input.Search)
	})
}

// latestDeputy is the last day that a deputy can have. Without an end somebody would stay one because nobody thinks of it.
func latestDeputy(today time.Time) time.Time { return today.AddDate(1, 0, 0) }

func (a *Access) deputy(ctx context.Context, session *session) (*ownDeputyOutput, error) {
	now := a.now()
	today := access.Today(now, a.zone)
	own := OwnDeputy{Today: today.Format(time.DateOnly), LatestDay: latestDeputy(today).Format(time.DateOnly), SignInAgain: !access.Fresh(session.signedInAt, now)}
	deputy, err := a.store.DeputyOf(ctx, session.personID, today)
	if err != nil {
		return nil, err
	}
	if deputy != nil {
		own.Deputy = &Deputy{
			PersonName: PersonName(deputy.PersonName), Active: deputy.Active,
			FirstDay: deputy.FirstDay.Format(time.DateOnly), LastDay: deputy.LastDay.Format(time.DateOnly),
		}
	}
	return &ownDeputyOutput{Body: own}, nil
}

func (a *Access) chooseDeputy(ctx context.Context, session *session, wanted DeputyChoice) error {
	now := a.now()
	today := access.Today(now, a.zone)
	var wrong []string
	if wanted.DeputyID == session.personID {
		wrong = append(wrong, "body.deputyId")
	}
	firstDay, err := time.Parse(time.DateOnly, wanted.FirstDay)
	if err != nil || firstDay.Before(today) || firstDay.After(latestDeputy(today)) {
		wrong = append(wrong, "body.firstDay")
	}
	lastDay, err := time.Parse(time.DateOnly, wanted.LastDay)
	if err != nil || lastDay.Before(today) || lastDay.Before(firstDay) || lastDay.After(latestDeputy(today)) {
		wrong = append(wrong, "body.lastDay")
	}
	if len(wrong) > 0 {
		return invalid(wrong...)
	}
	if !access.Fresh(session.signedInAt, now) {
		return fail(codeNotFresh)
	}
	err = a.store.SetDeputy(ctx, session.personID, wanted.DeputyID, firstDay, lastDay, today, now)
	if errors.Is(err, store.ErrNoDeputy) {
		return invalid("body.deputyId")
	}
	return err
}

func (a *Access) colleagues(ctx context.Context, personID, search string) (*colleaguesOutput, error) {
	// Spaces would find everybody.
	if !isText(search) || utf8.RuneCountInString(strings.TrimSpace(search)) < 2 {
		return nil, invalid("query.search")
	}
	found, err := a.store.Colleagues(ctx, personID, search)
	if err != nil {
		return nil, err
	}
	people := make([]PersonName, len(found))
	for i, one := range found {
		people[i] = PersonName(one)
	}
	return &colleaguesOutput{Body: ColleagueList{People: people}}, nil
}
