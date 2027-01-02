package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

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
	edit     error
	edited   []keycloak.NewPerson
	meantime func()
	atTheEnd func()
}

func (f *fakeAccounts) EditPerson(_ context.Context, _ string, person keycloak.NewPerson) error {
	if f.edit == nil {
		f.edited = append(f.edited, person)
	}
	return f.edit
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
	if f.atTheEnd != nil {
		f.atTheEnd()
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

func (p *portal) post(path, body string) (int, PersonDetails, Code) {
	p.Helper()
	return p.ask(http.MethodPost, path, body)
}

func (p *portal) ask(method, path, body string) (int, PersonDetails, Code) {
	p.Helper()
	response := p.send(method, path, body, "Content-Type", "application/json")
	var person PersonDetails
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

func (p *portal) invited(body string) PersonDetails {
	p.Helper()
	status, person, code := p.post("/people", body)
	if status != http.StatusCreated {
		p.Fatalf("invite: %d %s", status, code)
	}
	return person
}

func (p *portal) read(id string) PersonDetails {
	p.Helper()
	_, person, _ := p.ask(http.MethodGet, "/people/"+id, "")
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
		{http.MethodPut, somebody, `{"givenName":"Mia","familyName":"Doe","email":"mia@example.org","version":"2026-12-29T09:30:00Z"}`},
		{http.MethodPut, somebody + "/administrator", `{"administrator":true}`},
		{http.MethodPut, somebody + "/auditor", `{"auditor":true}`},
		{http.MethodPut, somebody + "/active", `{"active":false}`},
		{http.MethodPut, somebody + "/last-day", `{"lastDay":"2027-01-31"}`},
	}
	for _, r := range requests {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 401, codeSessionMissing)
	}
	p.signIn()
	for _, r := range requests {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 403, codeNotAllowed)
	}
	if p.accounts.made != 0 || len(p.accounts.sent) != 0 || len(p.accounts.edited) != 0 {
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

// change returns a person as the body of a change, with some fields replaced.
func change(person PersonDetails, fields map[string]any) string {
	body := map[string]any{"givenName": person.GivenName, "familyName": person.FamilyName, "email": person.Email, "version": person.Version}
	if person.Manager != nil {
		body["managerId"] = person.Manager.ID
	}
	for name, value := range fields {
		if value == nil {
			delete(body, name)
		} else {
			body[name] = value
		}
	}
	content, _ := json.Marshal(body)
	return string(content)
}

func TestEditAPerson(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	path := "/people/" + person.ID
	jane := p.list("?search=jane").People[0]
	for body, location := range map[string]string{
		change(person, map[string]any{"givenName": ""}):                                                   "body.givenName",
		change(person, map[string]any{"familyName": "<b>"}):                                               "body.familyName",
		change(person, map[string]any{"email": "mia"}):                                                    "body.email",
		change(person, map[string]any{"email": nil}):                                                      "body.email",
		change(person, map[string]any{"email": strings.Repeat("m", 65) + "@b.org"}):                       "body.email",
		change(person, map[string]any{"managerId": "jane"}):                                               "body.managerId",
		change(person, map[string]any{"managerId": strings.Replace(person.ID, person.ID[:4], "ffff", 1)}): "body.managerId",
	} {
		problem := wantProblem(t, p.send(http.MethodPut, path, body, "Content-Type", "application/json"), 422, codeInvalid)
		if len(problem.Errors) == 0 || problem.Errors[0].Location != location {
			t.Errorf("%s: %+v, want %s", body, problem.Errors, location)
		}
	}
	if status, _, code := p.ask(http.MethodPut, path, change(person, map[string]any{"managerId": person.ID})); status != 409 || code != codeManagerCircle {
		t.Errorf("their own manager: %d %s", status, code)
	}
	if status, _, code := p.ask(http.MethodPut, "/people/0194d3a0-0000-7000-8000-000000000000", change(person, nil)); status != 404 || code != codeNotFound {
		t.Errorf("nobody: %d %s", status, code)
	}

	// The manager is not known to the engine, so it is not needed.
	p.accounts.edit = errors.New("down")
	status, managed, code := p.ask(http.MethodPut, path, change(person, map[string]any{"managerId": jane.ID}))
	if status != 200 || managed.Manager == nil || managed.Manager.ID != jane.ID || managed.Invitation == nil {
		t.Fatalf("a manager: %d %s %+v", status, code, managed)
	}
	renamed := map[string]any{"givenName": "Maria"}
	if status, _, code := p.ask(http.MethodPut, path, change(managed, renamed)); status != 503 || code != codeEngineMissing {
		t.Errorf("the engine is down: %d %s", status, code)
	}
	if status, _, code := p.ask(http.MethodPut, path, change(person, renamed)); status != 409 || code != codePersonChanged {
		t.Errorf("an earlier state: %d %s", status, code)
	}
	p.accounts.edit = nil
	status, after, code := p.ask(http.MethodPut, path, change(managed, renamed))
	if status != 200 || after.DisplayName != "Maria Weber" || after.Invitation == nil {
		t.Fatalf("a name: %d %s %+v", status, code, after)
	}
	if want := (keycloak.NewPerson{Username: "mia.weber", Email: "mia@example.org", GivenName: "Maria", FamilyName: "Weber"}); len(p.accounts.edited) != 1 || p.accounts.edited[0] != want {
		t.Errorf("edited %+v, want %+v", p.accounts.edited, want)
	}
	p.accounts.edit = keycloak.ErrNoAccount
	if status, _, code := p.ask(http.MethodPut, path, change(after, map[string]any{"givenName": "Mia"})); status != 200 {
		t.Errorf("somebody invited without an account: %d %s", status, code)
	}
	named := change(p.read(jane.ID), map[string]any{"givenName": "Jane", "familyName": "Roe", "email": "jane@example.org"})
	if status, _, code := p.ask(http.MethodPut, "/people/"+jane.ID, named); status != 409 || code != codeAccountMissing {
		t.Errorf("somebody active without an account: %d %s", status, code)
	}
	// No invitation counts, so the next one makes the account from what is here. Until then the engine keeps the earlier one.
	p.execute("update person set invited_at = null where status = 'invited'")
	status, after, code = p.ask(http.MethodPut, path, change(p.read(after.ID), map[string]any{"givenName": "Mia"}))
	if status != 200 || after.GivenName != "Mia" || len(p.accounts.edited) != 1 {
		t.Errorf("without an invitation: %d %s %+v", status, code, after)
	}
}

func TestAnotherAddressBeforeTheFirstSignInGetsAnotherInvitation(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	path := "/people/" + person.ID
	moved := map[string]any{"email": "right@example.org"}

	p.people.mail = false
	if status, _, code := p.ask(http.MethodPut, path, change(person, moved)); status != 409 || code != codeMailMissing {
		t.Errorf("without a mail server: %d %s", status, code)
	}
	p.people.mail = true
	p.accounts.replace = keycloak.ErrEmailTaken
	if status, _, code := p.ask(http.MethodPut, path, change(person, moved)); status != 409 || code != codeEmailTaken {
		t.Errorf("a taken address: %d %s", status, code)
	}
	p.accounts.replace = nil
	status, after, code := p.ask(http.MethodPut, path, change(person, moved))
	if status != 200 || after.Email != "right@example.org" || after.Invitation == nil {
		t.Fatalf("another address: %d %s %+v", status, code, after)
	}
	if got := strings.Join(p.accounts.sent, " "); got != "engine-1 engine-2" || len(p.accounts.edited) != 0 {
		t.Errorf("sent to %s, edited %v, want a new account", got, p.accounts.edited)
	}
	// The same address in other letters goes to the same mailbox.
	status, after, code = p.ask(http.MethodPut, path, change(after, map[string]any{"email": "Right@example.org"}))
	if status != 200 || after.Email != "Right@example.org" || len(p.accounts.sent) != 2 {
		t.Errorf("other letters: %d %s %+v", status, code, after)
	}
	// The engine fails after the portal has saved the change: no invitation counts, and it can be sent again.
	p.accounts.add = errors.New("down")
	status, after, code = p.ask(http.MethodPut, path, change(after, map[string]any{"email": "new@example.org"}))
	if status != 200 || after.Email != "new@example.org" || after.Invitation != nil || len(p.accounts.sent) != 2 {
		t.Errorf("a failure halfway: %d %s %+v", status, code, after)
	}
	p.accounts.add = nil
	p.accounts.accounts["mia.weber"] = "engine-2"
	if status, after, code = p.post(path+"/invitation", ""); status != 200 || after.Invitation == nil || len(p.accounts.sent) != 3 {
		t.Errorf("again: %d %s %+v", status, code, after)
	}
}

// The account is set up with this address already, although the portal has another one since a correction stopped halfway.
func TestTheAddressOfTheAccountCanComeBack(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	p.execute("update person set email = 'wrong@example.org', invited_at = null where status = 'invited'")
	p.accounts.replace = keycloak.ErrSetUp
	status, after, code := p.ask(http.MethodPut, "/people/"+person.ID, change(person, nil))
	if status != 200 || after.Email != "mia@example.org" || len(p.accounts.edited) != 1 || p.accounts.made != 1 {
		t.Errorf("%d %s %+v, edited %v", status, code, after, p.accounts.edited)
	}
}

// Whoever read the wrong mailbox may have set up the account before the address was corrected.
func TestNobodySignsInWithTheAddressBeforeACorrection(t *testing.T) {
	p := newPortal(t)
	p.signIn()
	p.execute("update person set email = 'right@example.org'")
	p.execute("alter table person disable trigger person_keeps_account; update person set status = 'invited'")
	p.send(http.MethodGet, "/sign-in", "")
	p.wantRedirect(p.send(http.MethodGet, goodAnswer, ""), "/sign-in-failed?reason=failed")
}

func TestSetAdministrator(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	jane := p.list("?search=jane").People[0]
	set := func(id string, wanted bool) (int, PersonDetails, Code) {
		return p.ask(http.MethodPut, "/people/"+id+"/administrator", fmt.Sprintf(`{"administrator":%v}`, wanted))
	}
	if status, _, code := set(jane.ID, false); status != 409 || code != codeOwnRole {
		t.Errorf("the own role: %d %s", status, code)
	}
	if status, _, code := set(person.ID, true); status != 409 || code != codeNotActive {
		t.Errorf("somebody invited: %d %s", status, code)
	}
	if status, _, code := set("0194d3a0-0000-7000-8000-000000000000", true); status != 404 || code != codeNotFound {
		t.Errorf("nobody: %d %s", status, code)
	}
	p.execute("update person set status = 'active'")
	for _, wanted := range []bool{true, false} {
		if status, after, code := set(person.ID, wanted); status != 200 || after.Administrator != wanted {
			t.Errorf("%v: %d %s %+v", wanted, status, code, after)
		}
	}
}

func TestAnAuditorReadsAndChangesNothing(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	jane := p.list("?search=jane").People[0]
	set := func(id string, wanted bool) (int, PersonDetails, Code) {
		return p.ask(http.MethodPut, "/people/"+id+"/auditor", fmt.Sprintf(`{"auditor":%v}`, wanted))
	}
	if status, _, code := set(person.ID, true); status != 409 || code != codeNotActive {
		t.Errorf("somebody invited: %d %s", status, code)
	}
	p.execute("update person set status = 'active'")
	for _, wanted := range []bool{true, false} {
		if status, after, code := set(person.ID, wanted); status != 200 || after.Auditor != wanted || after.Administrator {
			t.Errorf("%v: %d %s %+v", wanted, status, code, after)
		}
	}
	if status, _, code := set(jane.ID, true); status != 200 {
		t.Fatalf("Jane: %d %s", status, code)
	}
	if status, _, code := set(jane.ID, false); status != 409 || code != codeOwnRole {
		t.Errorf("the own role: %d %s", status, code)
	}

	p.execute("update portal_role set ended_at = now() where role = 'administrator' and ended_at is null")
	if current := answered[CurrentSession](p, http.MethodGet, "/session", "", 200); !current.Auditor || current.Administrator {
		t.Errorf("session = %+v", current)
	}
	for _, path := range []string{"/log-entries", "/log-entries/1", "/report"} {
		if response := p.send(http.MethodGet, path, ""); response.Code != 200 {
			t.Errorf("%s: %d %s", path, response.Code, response.Body)
		}
	}
	// Whatever is only for administrators, also what comes later.
	s := newServer(slog.New(slog.DiscardHandler), nil)
	s.registerAll()
	refused := 0
	for path, item := range s.huma.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if op == nil {
				continue
			}
			switch op.Metadata[permissionKey] {
			case permissionAuditor:
				if method != http.MethodGet {
					t.Errorf("%s: an auditor changes something", op.OperationID)
				}
			case permissionAdministrator:
				refused++
				address := strings.TrimPrefix(regexp.MustCompile(`{[^}]+}`).ReplaceAllString(path, person.ID), basePath)
				wantProblem(t, p.send(method, address, `{}`, "Content-Type", "application/json"), 403, codeNotAllowed)
			}
		}
	}
	if refused < 20 {
		t.Errorf("only %d operations are for administrators", refused)
	}
	p.execute("update portal_role set ended_at = now() where ended_at is null")
	for _, path := range []string{"/log-entries", "/report"} {
		wantProblem(t, p.send(http.MethodGet, path, ""), 403, codeNotAllowed)
	}
}

func TestDeactivateAndReactivate(t *testing.T) {
	p := administered(t)
	jane := p.list("").People[0]
	person := p.invited(mia)
	path := "/people/" + person.ID + "/active"
	if status, _, code := p.ask(http.MethodPut, "/people/"+jane.ID+"/active", `{"active":false}`); status != 409 || code != codeOwnAccount {
		t.Errorf("themselves: %d %s", status, code)
	}
	if status, _, code := p.ask(http.MethodPut, "/people/0194d3a0-0000-7000-8000-000000000000/active", `{"active":false}`); status != 404 || code != codeNotFound {
		t.Errorf("nobody: %d %s", status, code)
	}
	if status, _, code := p.ask(http.MethodPut, path, `{}`); status != 422 || code != codeInvalid {
		t.Errorf("nothing said: %d %s", status, code)
	}
	status, left, code := p.ask(http.MethodPut, path, `{"active":false}`)
	if status != 200 || left.Status != "left" || left.Invitation != nil {
		t.Fatalf("deactivate: %d %s %+v", status, code, left)
	}
	change := fmt.Sprintf(`{"givenName":"Mia","familyName":"Doe","email":"mia@example.org","version":%q}`, left.Version.Format(time.RFC3339Nano))
	if status, _, code := p.ask(http.MethodPut, "/people/"+person.ID, change); status != 409 || code != codeLeft {
		t.Errorf("a change: %d %s", status, code)
	}
	// Neither may a new address make a new account.
	if status, _, code := p.ask(http.MethodPut, "/people/"+person.ID, strings.Replace(change, "mia@", "new@", 1)); status != 409 || code != codeLeft {
		t.Errorf("a new address: %d %s", status, code)
	}
	if status, _, code := p.post("/people/"+person.ID+"/invitation", ""); status != 409 || code != codeNotInvited {
		t.Errorf("an invitation: %d %s", status, code)
	}
	if len(p.accounts.edited) != 0 || p.accounts.made != 1 || len(p.accounts.sent) != 1 {
		t.Error("the account of somebody who left was changed")
	}
	if status, back, code := p.ask(http.MethodPut, path, `{"active":true}`); status != 200 || back.Status != "invited" {
		t.Errorf("reactivate: %d %s %+v", status, code, back)
	}
	if status, again, code := p.post("/people/"+person.ID+"/invitation", ""); status != 200 || again.Invitation == nil {
		t.Errorf("an invitation after the return: %d %s", status, code)
	}
	p.accounts.meantime = func() { _, _, _ = p.ask(http.MethodPut, path, `{"active":false}`) }
	if status, _, code := p.post("/people/"+person.ID+"/invitation", ""); status != 409 || code != codePersonChanged {
		t.Errorf("deactivated in the meantime: %d %s", status, code)
	}
	p.accounts.meantime = nil
	if status, _, code := p.ask(http.MethodPut, path, `{"active":true}`); status != 200 {
		t.Fatalf("reactivate: %d %s", status, code)
	}
	sent := len(p.accounts.sent)
	p.accounts.atTheEnd = func() { _, _, _ = p.ask(http.MethodPut, path, `{"active":false}`) }
	if status, _, code := p.post("/people/"+person.ID+"/invitation", ""); status != 409 || code != codeLeft || len(p.accounts.sent) != sent {
		t.Errorf("deactivated at the last moment: %d %s, %d sent", status, code, len(p.accounts.sent)-sent)
	}
}

func TestTheLastDayOfAPerson(t *testing.T) {
	p := administered(t)
	person := p.invited(mia)
	path := "/people/" + person.ID + "/last-day"
	// It is 4 January in the time zone of the organization.
	for _, day := range []string{"2027-01-03", "2027-02-30", "tomorrow"} {
		wantProblem(t, p.send(http.MethodPut, path, fmt.Sprintf(`{"lastDay":%q}`, day), "Content-Type", "application/json"), 422, codeInvalid)
	}
	jane := p.list("?search=jane").People[0]
	if status, _, code := p.ask(http.MethodPut, "/people/"+jane.ID+"/last-day", `{"lastDay":"2027-01-31"}`); status != 409 || code != codeOwnAccount {
		t.Errorf("the own one: %d %s", status, code)
	}
	if person.Today != "2027-01-04" || person.LastDay != "" {
		t.Errorf("person = %+v", person)
	}
	// Whoever is invited is that above all.
	for _, one := range [][2]string{{"invited", "invited"}, {"active", "leaving"}} {
		status, want := one[0], one[1]
		p.execute("update person set status = '" + status + "' where username = 'mia.weber'")
		if code, after, _ := p.ask(http.MethodPut, path, `{"lastDay":"2027-01-04"}`); code != 200 || after.LastDay != "2027-01-04" || after.Status != want {
			t.Errorf("%s: %d %+v", status, code, after)
		}
		if listed := p.list("?search=mia").People[0]; listed.LastDay != "2027-01-04" || listed.Status != want {
			t.Errorf("in the list: %+v", listed)
		}
		if status != "active" {
			continue
		}
		if code, after, _ := p.ask(http.MethodPut, path, `{}`); code != 200 || after.LastDay != "" || after.Status != "active" {
			t.Errorf("stays: %d %+v", code, after)
		}
	}
}
