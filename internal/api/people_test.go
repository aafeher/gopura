package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store/storetest"
)

// fakeAccounts keeps the accounts by user name.
type fakeAccounts struct {
	accounts map[string]string
	made     int
	sent     []string
	add      error
	replace  error
	send     error
	meantime func()
}

func (f *fakeAccounts) AddInvited(_ context.Context, person keycloak.NewPerson) (string, error) {
	if f.add != nil {
		return "", f.add
	}
	if f.accounts[person.Username] == "" {
		f.made++
		f.accounts[person.Username] = fmt.Sprintf("engine-%d", f.made)
	}
	return f.accounts[person.Username], nil
}

func (f *fakeAccounts) ReplaceInvited(ctx context.Context, id string, person keycloak.NewPerson, begin func() error) (string, error) {
	if f.replace != nil {
		return "", f.replace
	}
	if f.accounts[person.Username] != id {
		return "", errors.New("another account was meant")
	}
	if f.meantime != nil {
		f.meantime()
	}
	if err := begin(); err != nil {
		return "", err
	}
	delete(f.accounts, person.Username)
	return f.AddInvited(ctx, person)
}

func (f *fakeAccounts) SendInvitation(ctx context.Context, id string) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("it could take forever")
	}
	if f.send == nil {
		f.sent = append(f.sent, id)
	}
	return f.send
}

const mia = `{"givenName":"Mia","familyName":"Weber","username":"mia.weber","email":"mia@example.org"}`

// administered is a portal where an administrator is signed in.
func administered(t *testing.T) *portal {
	t.Helper()
	p := newPortal(t)
	p.signIn()
	p.execute("insert into portal_role (person_id, role) select id, 'administrator' from person")
	return p
}

func (p *portal) execute(statement string) {
	p.Helper()
	if _, err := storetest.Connect(p.T, p.db.Owner).Exec(p.Context(), statement); err != nil {
		p.Fatal(err)
	}
}

func (p *portal) post(path, body string) (int, Person, Code) {
	p.Helper()
	response := p.send(http.MethodPost, path, body, "Content-Type", "application/json")
	var person Person
	var problem Problem
	into := any(&person)
	if response.Code >= http.StatusBadRequest {
		into = &problem
	}
	if err := json.Unmarshal(response.Body.Bytes(), into); err != nil {
		p.Fatalf("%s: %d %q", path, response.Code, response.Body)
	}
	return response.Code, person, problem.Code
}

func (p *portal) invited(body string) Person {
	p.Helper()
	status, person, code := p.post("/people", body)
	if status != http.StatusCreated {
		p.Fatalf("invite: %d %s", status, code)
	}
	return person
}

func (p *portal) list(query string) PeoplePage {
	p.Helper()
	response := p.send(http.MethodGet, "/people"+query, "")
	var page PeoplePage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || response.Code != http.StatusOK {
		p.Fatalf("list: %d %s", response.Code, response.Body)
	}
	return page
}

func TestOnlyAdministratorsSeeAndInvitePeople(t *testing.T) {
	p := newPortal(t)
	const somebody = "/people/0194d3a0-0000-7000-8000-000000000000"
	requests := [][3]string{
		{http.MethodGet, "/people", ""},
		{http.MethodGet, somebody, ""},
		{http.MethodPost, "/people", mia},
		{http.MethodPost, somebody + "/invitation", ""},
	}
	for _, r := range requests {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 401, codeSessionMissing)
	}
	p.signIn()
	for _, r := range requests {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 403, codeNotAllowed)
	}
	if p.accounts.made != 0 || len(p.accounts.sent) != 0 {
		t.Error("somebody without the role reached the sign-in engine")
	}
}

func TestInvite(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	if person.DisplayName != "Mia Weber" || person.Username != "mia.weber" || person.Email != "mia@example.org" ||
		person.Status != "invited" || person.Administrator {
		t.Errorf("person = %+v", person)
	}
	if person.Invitation == nil || !person.Invitation.SentAt.Equal(began) || !person.Invitation.ExpiresAt.Equal(began.Add(72*time.Hour)) {
		t.Errorf("invitation = %+v", person.Invitation)
	}
	if len(p.accounts.sent) != 1 || p.accounts.sent[0] != "engine-1" {
		t.Errorf("sent = %v", p.accounts.sent)
	}
	page := p.list("?search=weber")
	if len(page.People) != 1 || page.People[0].ID != person.ID || !page.CanInvite {
		t.Errorf("list = %+v", page)
	}
	if strings.Contains(p.log.String(), "mia") {
		t.Errorf("the log contains personal data: %s", &p.log)
	}

	// A second click.
	if status, _, code := p.post("/people", mia); status != http.StatusConflict || code != codeUsernameTaken {
		t.Errorf("the same again: %d %s", status, code)
	}
	if p.accounts.made != 1 || len(p.accounts.sent) != 1 {
		t.Error("the same person got two invitations")
	}
}

func TestInvitationsThatCannotBe(t *testing.T) {
	p := administered(t)
	for body, location := range map[string]string{
		strings.Replace(mia, "mia.weber", "Mia", 1):                       "body.username",
		strings.Replace(mia, "mia.weber", "mi", 1):                        "body.username",
		strings.Replace(mia, "mia@example.org", "mia", 1):                 "body.email",
		strings.Replace(mia, "mia@example.org", "a@b c", 1):               "body.email",
		strings.Replace(mia, "mia@example.org", "é@b.org", 1):             "body.email",
		strings.Replace(mia, `"Mia"`, `" "`, 1):                           "body.givenName",
		strings.Replace(mia, `"Mia"`, `"Mia (HR)"`, 1):                    "body.givenName",
		strings.Replace(mia, `"Mia"`, `"Mia <b>"`, 1):                     "body.givenName",
		strings.Replace(mia, `"Weber"`, `""`, 1):                          "body.familyName",
		strings.Replace(mia, `"mia@`, `"`+strings.Repeat("m", 65)+"@", 1): "body.email",
	} {
		problem := wantProblem(t, p.send(http.MethodPost, "/people", body, "Content-Type", "application/json"), 422, codeInvalid)
		if len(problem.Errors) == 0 || problem.Errors[0].Location != location {
			t.Errorf("%s: %+v, want %s", body, problem.Errors, location)
		}
	}
	for _, test := range []struct {
		failure error
		status  int
		code    Code
	}{
		{keycloak.ErrUsernameTaken, 409, codeUsernameTaken},
		{keycloak.ErrEmailTaken, 409, codeEmailTaken},
		{keycloak.ErrAccountRefused, 422, codeInvalid},
		{errors.New("down"), 503, codeEngineMissing},
	} {
		p.accounts.add = test.failure
		if status, _, code := p.post("/people", mia); status != test.status || code != test.code {
			t.Errorf("%v: %d %s, want %d %s", test.failure, status, code, test.status, test.code)
		}
	}
	if len(p.list("").People) != 1 || len(p.accounts.sent) != 0 {
		t.Error("somebody was added or invited after a failure")
	}
}

func TestNobodyIsInvitedWithoutAMailServer(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	p.people.mail = false
	other := strings.ReplaceAll(mia, "mia", "tom")
	for _, path := range []string{"/people", "/people/" + person.ID + "/invitation"} {
		if status, _, code := p.post(path, other); status != http.StatusConflict || code != codeMailMissing {
			t.Errorf("%s: %d %s", path, status, code)
		}
	}
	if p.list("").CanInvite || p.accounts.made != 1 {
		t.Error("the portal offers what it cannot do")
	}
}

func TestAnInvitationThatWasNotSentCanBeRepeated(t *testing.T) {
	p := administered(t)
	p.accounts.send = errors.New("no mail today")
	person := p.invited(mia)
	if person.Invitation != nil {
		t.Errorf("invitation = %+v, but none was sent", person.Invitation)
	}
	p.accounts.send = nil
	p.now = began.Add(time.Minute)
	status, again, code := p.post("/people/"+person.ID+"/invitation", "")
	if status != http.StatusOK || again.ID != person.ID || again.Invitation == nil || !again.Invitation.SentAt.Equal(p.now) {
		t.Errorf("again: %d %s %+v", status, code, again)
	}
	// Not to the account to which an earlier link leads.
	if len(p.accounts.sent) != 1 || p.accounts.sent[0] != "engine-2" {
		t.Errorf("sent = %v, want engine-2", p.accounts.sent)
	}
}

// Otherwise a link would lead into the account of somebody who uses it already.
func TestOnlyInvitedPeopleAreInvitedAgain(t *testing.T) {
	p := administered(t)
	jane := p.list("").People[0]
	invited := p.invited(mia)
	again := "/people/" + invited.ID + "/invitation"
	p.accounts.sent = nil

	if status, _, code := p.post("/people/"+jane.ID+"/invitation", ""); status != 409 || code != codeNotInvited {
		t.Errorf("somebody who signed in: %d %s", status, code)
	}
	if status, _, code := p.post("/people/0194d3a0-0000-7000-8000-000000000000/invitation", ""); status != 404 || code != codeNotFound {
		t.Errorf("nobody: %d %s", status, code)
	}
	p.accounts.replace = keycloak.ErrSetUp
	if status, _, code := p.post(again, ""); status != 409 || code != codeNotInvited {
		t.Errorf("somebody who has set up the account: %d %s", status, code)
	}
	p.accounts.replace = errors.New("down")
	if status, _, code := p.post(again, ""); status != 503 || code != codeEngineMissing {
		t.Errorf("without the engine: %d %s", status, code)
	}
	p.accounts.replace = nil
	p.accounts.meantime = func() { p.execute("update person set status = 'active' where username = 'mia.weber'") }
	if status, _, code := p.post(again, ""); status != 409 || code != codePersonChanged {
		t.Errorf("a sign-in in the meantime: %d %s", status, code)
	}
	// Now the portal knows it, and leaves the account in the engine alone.
	p.accounts.meantime = func() { t.Error("the account of somebody who signed in was deleted") }
	if status, _, code := p.post(again, ""); status != 409 || code != codeNotInvited {
		t.Errorf("after the sign-in: %d %s", status, code)
	}
	if len(p.accounts.sent) != 0 {
		t.Errorf("sent = %v", p.accounts.sent)
	}
}

func TestThePeopleComeInPages(t *testing.T) {
	p := administered(t)
	for _, name := range []string{"Zoe", "Ádám", "Bea", "bence"} {
		p.invited(fmt.Sprintf(`{"givenName":%q,"familyName":"Kiss","username":"user-%x","email":"%x@example.org"}`, name, name, name))
	}
	var names []string
	query := "?limit=2"
	for range 5 {
		page := p.list(query)
		for _, person := range page.People {
			names = append(names, strings.Fields(person.DisplayName)[0])
		}
		if page.Next == "" {
			break
		}
		query = "?limit=2&cursor=" + page.Next
	}
	if got := strings.Join(names, " "); got != "Ádám Bea bence Jane Zoe" {
		t.Errorf("people = %s", got)
	}
	bad := base64.RawURLEncoding.EncodeToString([]byte(`["a","b"]`))
	for _, query := range []string{"?cursor=x", "?cursor=" + bad, "?limit=0", "?limit=101", "?search=" + url.QueryEscape("a\x00"), "?search=%ff"} {
		wantProblem(t, p.send(http.MethodGet, "/people"+query, ""), 422, codeInvalid)
	}
	for _, id := range []string{"someone", "urn:uuid:0194d3a0-0000-7000-8000-000000000000"} {
		wantProblem(t, p.send(http.MethodGet, "/people/"+id, ""), 422, codeInvalid)
	}
	wantProblem(t, p.send(http.MethodGet, "/people/0194d3a0-0000-7000-8000-000000000000", ""), 404, codeNotFound)
}

// The earlier link may be dead by then, so the list must not say that it works.
func TestAfterAFailureHalfwayNoInvitationCounts(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	p.accounts.add = errors.New("down")
	if status, _, code := p.post("/people/"+person.ID+"/invitation", ""); status != 503 || code != codeEngineMissing {
		t.Fatalf("again: %d %s", status, code)
	}
	if now := p.list("?search=mia").People[0]; now.Invitation != nil {
		t.Errorf("invitation = %+v, want none", now.Invitation)
	}
}
