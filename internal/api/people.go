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

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

// Sending an e-mail can take the engine a while. Together with the rest it must fit into the time for an answer.
const invitationTimeout = 40 * time.Second

// Meanwhile the person is locked and a connection to the database is taken, so it must not last.
const editTimeout = 2 * engineTimeout

// Accounts is what the API needs from the sign-in engine to manage people.
type Accounts interface {
	AddInvited(ctx context.Context, person keycloak.NewPerson) (string, error)
	ReplaceInvited(ctx context.Context, id string, person keycloak.NewPerson, begin func() error) (string, error)
	SendInvitation(ctx context.Context, id string) error
	EditPerson(ctx context.Context, id string, person keycloak.NewPerson) error
}

// People manages the people of the portal.
type People struct {
	logger   *slog.Logger
	store    *store.Store
	accounts Accounts
	// mail says whether there is a mail server. Without one nobody can be invited.
	mail bool
	// zone says when a day is over.
	zone *time.Location
	now  func() time.Time
}

// NewPeople returns the people in the database. The zone is the one of the organization.
func NewPeople(logger *slog.Logger, db *store.Store, accounts Accounts, mail bool, zone *time.Location) *People {
	return &People{logger: logger, store: db, accounts: accounts, mail: mail, zone: zone, now: time.Now}
}

// Person is exported because its name becomes the name of the type in the client.
type Person struct {
	ID            string      `json:"id"`
	DisplayName   string      `json:"displayName"`
	Username      string      `json:"username" doc:"The name for the sign-in"`
	Email         string      `json:"email,omitempty" doc:"Missing if the person has none"`
	Status        string      `json:"status" enum:"invited,active,leaving,left" doc:"Invited people have not signed in yet. Whoever is leaving has a last day, and can do everything until then."`
	LastDay       string      `json:"lastDay,omitempty" format:"date" doc:"When it is over, the person is deactivated. Missing if they stay."`
	Administrator bool        `json:"administrator" doc:"Whether the person may manage the portal"`
	Auditor       bool        `json:"auditor" doc:"Whether the person may read the log and the reports"`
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

// PersonDetails is exported for the same reason.
type PersonDetails struct {
	Person
	GivenName  string    `json:"givenName,omitempty" doc:"Missing if nobody has told the portal"`
	FamilyName string    `json:"familyName,omitempty" doc:"Missing if nobody has told the portal"`
	Manager    *Manager  `json:"manager,omitempty" doc:"Missing if the person has none"`
	Today      string    `json:"today" format:"date" doc:"As the organization counts it. A last day cannot be before it."`
	Version    time.Time `json:"version" doc:"Changes with every change of the person. The next change sends it back."`
}

// Manager is exported for the same reason.
type Manager struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Username    string `json:"username"`
}

// PersonChange is exported for the same reason. The rules are those of an invitation.
type PersonChange struct {
	GivenName  string    `json:"givenName" minLength:"1" maxLength:"255" pattern:"^[^\\s\\x00-\\x1f\\x7f<>&\"$%!#?§;*~/|^=()\\[\\]{}\\\\]+( [^\\s\\x00-\\x1f\\x7f<>&\"$%!#?§;*~/|^=()\\[\\]{}\\\\]+)*$"`
	FamilyName string    `json:"familyName" minLength:"1" maxLength:"255" pattern:"^[^\\s\\x00-\\x1f\\x7f<>&\"$%!#?§;*~/|^=()\\[\\]{}\\\\]+( [^\\s\\x00-\\x1f\\x7f<>&\"$%!#?§;*~/|^=()\\[\\]{}\\\\]+)*$"`
	Email      string    `json:"email,omitempty" maxLength:"255" pattern:"^[A-Za-z0-9_%+-]+(\\.[A-Za-z0-9_%+-]+)*@[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$" doc:"Only somebody who has none can do without"`
	ManagerID  string    `json:"managerId,omitempty" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$" doc:"Missing if the person has none"`
	Version    time.Time `json:"version" doc:"The one that was shown. If the person has changed since, the change is refused."`
}

// AdministratorChange is exported for the same reason.
type AdministratorChange struct {
	Administrator bool `json:"administrator"`
}

// AuditorChange is exported for the same reason.
type AuditorChange struct {
	Auditor bool `json:"auditor"`
}

// ActiveChange is exported for the same reason.
type ActiveChange struct {
	Active bool `json:"active"`
}

// LastDayChange is exported for the same reason.
type LastDayChange struct {
	LastDay string `json:"lastDay,omitempty" format:"date" doc:"Missing if the person stays"`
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
	personOutput  struct{ Body PersonDetails }
	newInvitation struct{ Body NewInvitation }
	personChange  struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body PersonChange
	}
	administratorChange struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body AdministratorChange
	}
	auditorChange struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body AuditorChange
	}
	activeChange struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body ActiveChange
	}
	lastDayChange struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body LastDayChange
	}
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
		id: "edit-person", method: http.MethodPut, path: "/people/{id}",
		summary:    "Change the names, the address and the manager. A new address of somebody who is invited gets a new invitation.",
		permission: permissionAdministrator,
		errors:     []int{http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable},
	}, func(ctx context.Context, input *personChange) (*personOutput, error) {
		return s.people.edit(ctx, input.ID, input.Body, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "set-administrator", method: http.MethodPut, path: "/people/{id}/administrator",
		summary: "Make somebody an administrator, or end that. Nobody ends their own role.", permission: permissionAdministrator,
		errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *administratorChange) (*personOutput, error) {
		return s.people.setAdministrator(ctx, input.ID, input.Body.Administrator, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "set-auditor", method: http.MethodPut, path: "/people/{id}/auditor",
		summary: "Let somebody read the log and the reports, or end that. Nobody ends their own role.", permission: permissionAdministrator,
		errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *auditorChange) (*personOutput, error) {
		return s.people.setAuditor(ctx, input.ID, input.Body.Auditor, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "set-active", method: http.MethodPut, path: "/people/{id}/active",
		summary:    "Deactivate somebody, who is signed out, loses every access and cannot sign in any more, or let them sign in again. Nobody deactivates themselves.",
		permission: permissionAdministrator,
		errors:     []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *activeChange) (*personOutput, error) {
		return s.people.setActive(ctx, input.ID, input.Body.Active, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "set-last-day", method: http.MethodPut, path: "/people/{id}/last-day",
		summary:    "Say when somebody leaves. They are deactivated as soon as that day is over. Nobody changes their own last day.",
		permission: permissionAdministrator,
		errors:     []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *lastDayChange) (*personOutput, error) {
		return s.people.setLastDay(ctx, input.ID, input.Body.LastDay, currentSession(ctx).personID)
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
	details := PersonDetails{Person: describe(person.PersonEntry), Version: person.Version, Today: access.Today(p.now(), p.zone).Format(time.DateOnly)}
	if person.GivenName != nil {
		details.GivenName = *person.GivenName
	}
	if person.FamilyName != nil {
		details.FamilyName = *person.FamilyName
	}
	if person.Manager != nil {
		manager := Manager(*person.Manager)
		details.Manager = &manager
	}
	return &personOutput{Body: details}, nil
}

func (p *People) edit(ctx context.Context, id string, wanted PersonChange, actorID string) (*personOutput, error) {
	if !isEmail(wanted.Email) {
		return nil, invalid(locationEmail)
	}
	// To the end, even if the browser no longer waits.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), invitationTimeout)
	defer cancel()
	person, err := p.store.Person(ctx, id)
	if err != nil {
		return nil, storeProblem(err)
	}
	change := store.Edit{GivenName: wanted.GivenName, FamilyName: wanted.FamilyName, Version: wanted.Version}
	if wanted.ManagerID != "" {
		change.ManagerID = &wanted.ManagerID
	}
	newAddress := false
	if wanted.Email != "" {
		change.Email = &wanted.Email
		newAddress = person.Email == nil || !strings.EqualFold(*person.Email, wanted.Email)
	} else if person.Email != nil {
		return nil, invalid(locationEmail)
	}
	account := keycloak.NewPerson{Username: person.Username, Email: wanted.Email, GivenName: wanted.GivenName, FamilyName: wanted.FamilyName}
	if person.Status == store.StatusInvited && newAddress {
		return p.inviteElsewhere(ctx, person, change, account, actorID)
	}
	// Without an invitation that counts, the next one makes the account from what is here. One that exists may be from
	// before a correction of the address, and must not get the new one.
	return p.save(ctx, person, change, account, actorID, person.Status != store.StatusInvited || person.InvitedAt != nil)
}

// save changes a person, and the account too if it counts.
func (p *People) save(
	ctx context.Context, person store.PersonDetail, change store.Edit, wanted keycloak.NewPerson, actorID string, account bool,
) (*personOutput, error) {
	var refused error
	err := p.store.EditPerson(ctx, person.ID, change, actorID, p.now(), func() error {
		if !account {
			return nil
		}
		waiting, cancel := context.WithTimeout(ctx, editTimeout)
		defer cancel()
		refused = p.accounts.EditPerson(waiting, person.KeycloakUserID, wanted)
		if errors.Is(refused, keycloak.ErrNoAccount) && person.Status == store.StatusInvited {
			p.logger.Warn("somebody who is invited has no account, the next invitation makes it", "person", person.ID)
			refused = nil
		}
		return refused
	})
	switch {
	case refused != nil:
		return nil, p.accountProblem(refused)
	case err != nil:
		return nil, storeProblem(err)
	}
	return p.get(ctx, person.ID)
}

// inviteElsewhere changes somebody who is invited and gets another address. Whoever reads the earlier mailbox has a link
// that opens the account, or has set it up already, so there has to be a new one. If that fails after the change is
// saved, the person has no invitation, and it can be sent again.
func (p *People) inviteElsewhere(
	ctx context.Context, person store.PersonDetail, change store.Edit, wanted keycloak.NewPerson, actorID string,
) (*personOutput, error) {
	if !p.mail {
		return nil, fail(codeMailMissing)
	}
	change.WithdrawInvitation = true
	saved := false
	account, err := p.accounts.ReplaceInvited(ctx, person.KeycloakUserID, wanted, func() error {
		err := p.store.EditPerson(ctx, person.ID, change, actorID, p.now(), nothing)
		saved = err == nil
		return err
	})
	if err == nil {
		err = p.store.ChangeAccount(ctx, person.ID, person.KeycloakUserID, account, wanted.Email, p.now())
	}
	switch {
	case err == nil:
		return p.send(ctx, person.ID, account, wanted.Email)
	case errors.Is(err, keycloak.ErrSetUp):
		// Back to the address with which the account was set up, after a correction that stopped halfway.
		return p.save(ctx, person, change, wanted, actorID, true)
	case saved:
		p.logger.Warn("an invitation to another address could not be prepared", "person", person.ID, "error", err)
		return p.get(context.WithoutCancel(ctx), person.ID)
	}
	return nil, p.accountProblem(err)
}

func nothing() error { return nil }

func (p *People) setAdministrator(ctx context.Context, id string, wanted bool, actorID string) (*personOutput, error) {
	if err := p.store.SetAdministrator(ctx, id, wanted, actorID, p.now()); err != nil {
		return nil, storeProblem(err)
	}
	return p.get(ctx, id)
}

func (p *People) setAuditor(ctx context.Context, id string, wanted bool, actorID string) (*personOutput, error) {
	if err := p.store.SetAuditor(ctx, id, wanted, actorID, p.now()); err != nil {
		return nil, storeProblem(err)
	}
	return p.get(ctx, id)
}

func (p *People) setActive(ctx context.Context, id string, wanted bool, actorID string) (*personOutput, error) {
	if err := p.store.SetActive(ctx, id, wanted, actorID, p.now()); err != nil {
		return nil, storeProblem(err)
	}
	return p.get(ctx, id)
}

func (p *People) setLastDay(ctx context.Context, id, wanted, actorID string) (*personOutput, error) {
	var day *time.Time
	now := p.now()
	if wanted != "" {
		last, err := time.Parse(time.DateOnly, wanted)
		if err != nil || last.Before(access.Today(now, p.zone)) {
			return nil, invalid("body.lastDay")
		}
		day = &last
	}
	if err := p.store.SetLastDay(ctx, id, day, actorID, now); err != nil {
		return nil, storeProblem(err)
	}
	return p.get(ctx, id)
}

func (p *People) invite(ctx context.Context, wanted NewInvitation, actorID string) (*personOutput, error) {
	if !p.mail {
		return nil, fail(codeMailMissing)
	}
	if !isEmail(wanted.Email) {
		return nil, invalid(locationEmail)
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
	return p.send(ctx, id, account, wanted.Email)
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
	}, func() error { return p.store.WithdrawInvitation(ctx, person, actorID, p.now()) })
	if err != nil {
		return nil, p.accountProblem(err)
	}
	if err := p.store.ChangeAccount(ctx, id, person.KeycloakUserID, account, *person.Email, p.now()); err != nil {
		return nil, p.accountProblem(err)
	}
	return p.send(ctx, id, account, *person.Email)
}

// send sends the invitation, and returns the person. If that fails, the person has no invitation, and it can be sent again.
func (p *People) send(ctx context.Context, id, account, email string) (*personOutput, error) {
	if err := p.accounts.SendInvitation(ctx, account); err != nil {
		p.logger.Warn("an invitation could not be sent", "person", id, "error", err)
	} else if err := p.store.InvitationSent(ctx, id, account, email, p.now()); err != nil {
		return nil, err
	}
	return p.get(ctx, id)
}

// accountProblem says what went wrong in the sign-in engine.
func (p *People) accountProblem(err error) error {
	if _, known := errors.AsType[*Problem](storeProblem(err)); known {
		return storeProblem(err)
	}
	switch {
	case errors.Is(err, keycloak.ErrNoAccount):
		return fail(codeAccountMissing)
	case errors.Is(err, keycloak.ErrUsernameTaken):
		return fail(codeUsernameTaken)
	case errors.Is(err, keycloak.ErrEmailTaken):
		return fail(codeEmailTaken)
	case errors.Is(err, keycloak.ErrSetUp):
		return fail(codeNotInvited)
	case errors.Is(err, keycloak.ErrAccountRefused):
		return fail(codeInvalid)
	}
	p.logger.Warn("the sign-in engine did not change an account", "error", err)
	return fail(codeEngineMissing)
}

// storeProblem says what the portal itself refused. Every other error stays as it is.
func storeProblem(err error) error {
	switch {
	case errors.Is(err, store.ErrNoPerson):
		return fail(codeNotFound)
	case errors.Is(err, store.ErrPersonChanged):
		return fail(codePersonChanged)
	case errors.Is(err, store.ErrManagerCircle):
		return fail(codeManagerCircle)
	case errors.Is(err, store.ErrNoManager):
		return invalid("body.managerId")
	case errors.Is(err, store.ErrNotActive):
		return fail(codeNotActive)
	case errors.Is(err, store.ErrLeft):
		return fail(codeLeft)
	case errors.Is(err, store.ErrOwnAccount):
		return fail(codeOwnAccount)
	case errors.Is(err, store.ErrLastAdministrator):
		return fail(codeLastAdministrator)
	case errors.Is(err, store.ErrOwnRole):
		return fail(codeOwnRole)
	case errors.Is(err, store.ErrNotAdministrator):
		return fail(codeNotAllowed)
	}
	return err
}

const locationEmail = "body.email"

// isEmail checks what the pattern cannot: the length of the part before the sign.
func isEmail(address string) bool { return strings.Index(address, "@") <= 64 }

func invalid(locations ...string) error {
	problem := fail(codeInvalid)
	for _, location := range locations {
		problem.Errors = append(problem.Errors, InputError{Location: location})
	}
	return problem
}

func describe(person store.PersonEntry) Person {
	described := Person{
		ID: person.ID, DisplayName: person.DisplayName, Username: person.Username, Status: person.Status, Administrator: person.Administrator, Auditor: person.Auditor,
	}
	if person.LastDay != nil {
		described.LastDay = person.LastDay.Format(time.DateOnly)
		if person.Status == store.StatusActive {
			described.Status = "leaving"
		}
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
