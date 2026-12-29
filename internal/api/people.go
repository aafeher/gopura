package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

// Sending an e-mail can take the engine a while. Together with the rest it must fit into the time for an answer.
const invitationTimeout = 40 * time.Second

// Accounts is what the API needs from the sign-in engine to invite people.
type Accounts interface {
	AddInvited(ctx context.Context, person keycloak.NewPerson) (string, error)
	ReplaceInvited(ctx context.Context, id string, person keycloak.NewPerson, begin func() error) (string, error)
	SendInvitation(ctx context.Context, id string) error
}

// People manages the people of the portal.
type People struct {
	logger   *slog.Logger
	store    *store.Store
	accounts Accounts
	// mail says whether there is a mail server. Without one nobody can be invited.
	mail bool
	now  func() time.Time
}

// NewPeople returns the people in the database.
func NewPeople(logger *slog.Logger, db *store.Store, accounts Accounts, mail bool) *People {
	return &People{logger: logger, store: db, accounts: accounts, mail: mail, now: time.Now}
}

// Person is exported because its name becomes the name of the type in the client.
type Person struct {
	ID            string      `json:"id"`
	DisplayName   string      `json:"displayName"`
	Username      string      `json:"username" doc:"The name for the sign-in"`
	Email         string      `json:"email,omitempty" doc:"Missing if the person has none"`
	Status        string      `json:"status" enum:"invited,active,leaving,left" doc:"Invited people have not signed in yet"`
	Administrator bool        `json:"administrator" doc:"Whether the person may manage the portal"`
	Invitation    *Invitation `json:"invitation,omitempty" doc:"The last one that was sent, as long as the person is invited. Missing if it could not be sent."`
}

// Invitation is exported for the same reason.
type Invitation struct {
	SentAt    time.Time `json:"sentAt"`
	ExpiresAt time.Time `json:"expiresAt" doc:"When the link stops working"`
}

// PeoplePage is exported for the same reason.
type PeoplePage struct {
	People    []Person `json:"people" nullable:"false"`
	Next      string   `json:"next,omitempty" doc:"The cursor of the next page. Missing on the last one."`
	CanInvite bool     `json:"canInvite" doc:"False without a mail server"`
}

// NewInvitation is exported for the same reason. The rules are those of the sign-in engine: names
// have none of the signs that mean something in a page or a command.
type NewInvitation struct {
	GivenName  string `json:"givenName" minLength:"1" maxLength:"255" pattern:"^[^\\s\\x00-\\x1f\\x7f<>&\"$%!#?§;*~/|^=()\\[\\]{}\\\\]+( [^\\s\\x00-\\x1f\\x7f<>&\"$%!#?§;*~/|^=()\\[\\]{}\\\\]+)*$"`
	FamilyName string `json:"familyName" minLength:"1" maxLength:"255" pattern:"^[^\\s\\x00-\\x1f\\x7f<>&\"$%!#?§;*~/|^=()\\[\\]{}\\\\]+( [^\\s\\x00-\\x1f\\x7f<>&\"$%!#?§;*~/|^=()\\[\\]{}\\\\]+)*$"`
	Username   string `json:"username" minLength:"3" maxLength:"255" pattern:"^[a-z0-9][a-z0-9._-]+[a-z0-9]$" doc:"It cannot be changed later"`
	Email      string `json:"email" maxLength:"255" pattern:"^[A-Za-z0-9_%+-]+(\\.[A-Za-z0-9_%+-]+)*@[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$"`
}

type (
	peopleInput struct {
		Search string `query:"search" maxLength:"255" doc:"Words that all have to be in the names or the address"`
		Cursor string `query:"cursor" maxLength:"2000"`
		Limit  int32  `query:"limit" minimum:"1" maximum:"100" default:"50"`
	}
	peopleOutput struct{ Body PeoplePage }
	personInput  struct {
		ID string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	}
	personOutput  struct{ Body Person }
	newInvitation struct{ Body NewInvitation }
)

func (s *server) registerPeople() {
	register(s, operation{
		id: "list-people", method: http.MethodGet, path: "/people", summary: "The people of the portal, by name",
		permission: permissionAdministrator,
	}, func(ctx context.Context, input *peopleInput) (*peopleOutput, error) { return s.people.list(ctx, input) })
	register(s, operation{
		id: "get-person", method: http.MethodGet, path: "/people/{id}", summary: "One person",
		permission: permissionAdministrator, errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, input *personInput) (*personOutput, error) {
		return s.people.get(ctx, input.ID)
	})
	register(s, operation{
		id: "invite-person", method: http.MethodPost, path: "/people", summary: "Invite somebody by e-mail",
		permission: permissionAdministrator, status: http.StatusCreated,
		errors: []int{http.StatusConflict, http.StatusServiceUnavailable},
	}, func(ctx context.Context, input *newInvitation) (*personOutput, error) {
		return s.people.invite(ctx, input.Body, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "renew-invitation", method: http.MethodPost, path: "/people/{id}/invitation",
		summary: "Send the invitation again. Links in earlier ones stop working.", permission: permissionAdministrator,
		errors: []int{http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable},
	}, func(ctx context.Context, input *personInput) (*personOutput, error) {
		return s.people.inviteAgain(ctx, input.ID, currentSession(ctx).personID)
	})
}

func (p *People) list(ctx context.Context, input *peopleInput) (*peopleOutput, error) {
	if !isText(input.Search) {
		return nil, invalid("query.search")
	}
	var after *store.Place
	if input.Cursor != "" {
		place, err := placeOf(input.Cursor)
		if err != nil {
			return nil, invalid("query.cursor")
		}
		after = &place
	}
	people, more, err := p.store.People(ctx, input.Search, after, input.Limit)
	if err != nil {
		return nil, err
	}
	page := PeoplePage{People: make([]Person, len(people)), CanInvite: p.mail}
	for i, person := range people {
		page.People[i] = describe(person)
	}
	if more {
		last := people[len(people)-1]
		page.Next = cursorOf(store.Place{Name: last.DisplayName, ID: last.ID})
	}
	return &peopleOutput{Body: page}, nil
}

func (p *People) get(ctx context.Context, id string) (*personOutput, error) {
	person, err := p.store.Person(ctx, id)
	if errors.Is(err, store.ErrNoPerson) {
		return nil, fail(codeNotFound)
	}
	if err != nil {
		return nil, err
	}
	return &personOutput{Body: describe(person.PersonEntry)}, nil
}

func (p *People) invite(ctx context.Context, wanted NewInvitation, actorID string) (*personOutput, error) {
	if !p.mail {
		return nil, fail(codeMailMissing)
	}
	// A pattern cannot count this part and the rest at once.
	if strings.Index(wanted.Email, "@") > 64 {
		return nil, invalid("body.email")
	}
	// To the end, even if the browser no longer waits.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), invitationTimeout)
	defer cancel()
	known, err := p.store.IsKnown(ctx, wanted.Username)
	if err != nil {
		return nil, err
	}
	if known {
		return nil, fail(codeUsernameTaken)
	}
	account, err := p.accounts.AddInvited(ctx, keycloak.NewPerson{
		Username: wanted.Username, Email: wanted.Email, GivenName: wanted.GivenName, FamilyName: wanted.FamilyName,
	})
	if err != nil {
		return nil, p.accountProblem(err)
	}
	id, err := p.store.AddInvited(ctx, store.Invited{
		KeycloakUserID: account, Username: wanted.Username, Email: wanted.Email, GivenName: wanted.GivenName, FamilyName: wanted.FamilyName,
	}, actorID, p.now())
	if errors.Is(err, store.ErrPersonKnown) {
		// Somebody else was faster.
		return nil, fail(codeUsernameTaken)
	}
	if err != nil {
		return nil, err
	}
	return p.send(ctx, id, account)
}

func (p *People) inviteAgain(ctx context.Context, id, actorID string) (*personOutput, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), invitationTimeout)
	defer cancel()
	person, err := p.store.Person(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoPerson):
		return nil, fail(codeNotFound)
	case err != nil:
		return nil, err
	case person.Status != store.StatusInvited || person.Email == nil || person.GivenName == nil || person.FamilyName == nil:
		return nil, fail(codeNotInvited)
	case !p.mail:
		return nil, fail(codeMailMissing)
	}
	account, err := p.accounts.ReplaceInvited(ctx, person.KeycloakUserID, keycloak.NewPerson{
		Username: person.Username, Email: *person.Email, GivenName: *person.GivenName, FamilyName: *person.FamilyName,
	}, func() error { return p.store.WithdrawInvitation(ctx, id, person.KeycloakUserID, actorID, p.now()) })
	if err != nil {
		return nil, p.accountProblem(err)
	}
	if err := p.store.ChangeAccount(ctx, id, person.KeycloakUserID, account, p.now()); err != nil {
		return nil, p.accountProblem(err)
	}
	return p.send(ctx, id, account)
}

// send sends the invitation, and returns the person. If that fails, the person has no invitation, and it can be sent again.
func (p *People) send(ctx context.Context, id, account string) (*personOutput, error) {
	if err := p.accounts.SendInvitation(ctx, account); err != nil {
		p.logger.Warn("an invitation could not be sent", "person", id, "error", err)
	} else if err := p.store.InvitationSent(ctx, id, account, p.now()); err != nil {
		return nil, err
	}
	return p.get(ctx, id)
}

// accountProblem says what went wrong in the sign-in engine.
func (p *People) accountProblem(err error) error {
	switch {
	case errors.Is(err, store.ErrPersonChanged):
		return fail(codePersonChanged)
	case errors.Is(err, keycloak.ErrUsernameTaken):
		return fail(codeUsernameTaken)
	case errors.Is(err, keycloak.ErrEmailTaken):
		return fail(codeEmailTaken)
	case errors.Is(err, keycloak.ErrSetUp):
		return fail(codeNotInvited)
	case errors.Is(err, keycloak.ErrAccountRefused):
		return fail(codeInvalid)
	}
	p.logger.Warn("the sign-in engine did not prepare an invitation", "error", err)
	return fail(codeEngineMissing)
}

func invalid(location string) error {
	problem := fail(codeInvalid)
	problem.Errors = []InputError{{Location: location}}
	return problem
}

func describe(person store.PersonEntry) Person {
	described := Person{
		ID: person.ID, DisplayName: person.DisplayName, Username: person.Username, Status: person.Status, Administrator: person.Administrator,
	}
	if person.Email != nil {
		described.Email = *person.Email
	}
	if person.Status == store.StatusInvited && person.InvitedAt != nil {
		described.Invitation = &Invitation{SentAt: *person.InvitedAt, ExpiresAt: person.InvitedAt.Add(keycloak.InvitationLifetime)}
	}
	return described
}

// isText says whether the database can take this as a text.
func isText(value string) bool { return utf8.ValidString(value) && !strings.ContainsRune(value, 0) }

func cursorOf(place store.Place) string {
	content, _ := json.Marshal([]string{place.Name, place.ID}) // Two texts never fail.
	return base64.RawURLEncoding.EncodeToString(content)
}

func placeOf(cursor string) (store.Place, error) {
	content, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return store.Place{}, err
	}
	var parts [2]string
	if err := json.Unmarshal(content, &parts); err != nil {
		return store.Place{}, err
	}
	if _, err := uuid.Parse(parts[1]); err != nil || !isText(parts[0]) {
		return store.Place{}, errors.New("not a place in the list")
	}
	return store.Place{Name: parts[0], ID: parts[1]}, nil
}
