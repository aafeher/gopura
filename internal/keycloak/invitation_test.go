package keycloak

import (
	"errors"
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
)

var (
	actionLink = regexp.MustCompile(testPortal + `/realms/gopura/login-actions/action-token\S+`)
	nextLink   = regexp.MustCompile(`href="([^"]*login-actions/action-token[^"]*)"`)
	newSecret  = regexp.MustCompile(`name="totpSecret" value="([^"]+)"`)
)

// withMail prepares an engine that sends its messages to the tests.
func withMail(t *testing.T) (*Service, *session) {
	t.Helper()
	s, a, _ := withJane(t)
	do(t, a, http.MethodPut, "/admin/realms/gopura", object{"smtpServer": object{
		"host": testcontainers.HostInternal, "port": strconv.Itoa(mailPort), "from": "gopura@example.org",
	}}, nil)
	return s, a
}

// sent returns the link in the next message.
func sent(t *testing.T) string {
	t.Helper()
	select {
	case message := <-mails:
		content, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(message)))
		if link := actionLink.Find(content); err == nil && link != nil {
			return string(link)
		}
		t.Fatalf("no link in the message: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("no message")
	}
	return ""
}

// open follows a link to the first task, and returns that page. Otherwise it returns nil.
func open(t *testing.T, visit func(method, address string, form url.Values) *http.Response, link string) []byte {
	t.Helper()
	page, err := io.ReadAll(visit(http.MethodGet, link, nil).Body)
	next := nextLink.FindSubmatch(page)
	if err != nil || next == nil {
		return nil
	}
	response := visit(http.MethodGet, strings.ReplaceAll(string(next[1]), "&amp;", "&"), nil)
	if response.StatusCode == http.StatusFound {
		response = visit(http.MethodGet, response.Header.Get("Location"), nil)
	}
	if page, err = io.ReadAll(response.Body); err != nil || newSecret.Find(page) == nil {
		return nil
	}
	return page
}

func nothing() error { return nil }

func addressOfForm(t *testing.T, page []byte) string {
	t.Helper()
	found := action.FindSubmatch(page)
	if found == nil {
		t.Fatalf("no form: %s", page)
	}
	return strings.ReplaceAll(string(found[1]), "&amp;", "&")
}

func TestAnInvitationWorksOnceAndOnlyTheLastOne(t *testing.T) {
	s, a := withMail(t)
	first, err := s.AddInvited(t.Context(), anna)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SendInvitation(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	earlier := sent(t)
	if open(t, browse(t, s), earlier) == nil {
		t.Fatal("the link does not open, so the rest would prove nothing")
	}
	second, err := s.ReplaceInvited(t.Context(), first, anna, nothing)
	if err != nil || second == first {
		t.Fatalf("ReplaceInvited() = %q, %v, want another account than %q", second, err, first)
	}
	if err := s.SendInvitation(t.Context(), second); err != nil {
		t.Fatal(err)
	}
	link := sent(t)
	if open(t, browse(t, s), earlier) != nil {
		t.Error("the link of the earlier invitation still opens")
	}

	visit := browse(t, s)
	page := open(t, visit, link)
	if page == nil {
		t.Fatal("the link does not open")
	}
	key := string(newSecret.FindSubmatch(page)[1])
	response := visit(http.MethodPost, addressOfForm(t, page), url.Values{"totp": {codeOf(key)}, "totpSecret": {key}, "userLabel": {"Phone"}})
	if page, err = io.ReadAll(response.Body); err != nil || !strings.Contains(string(page), "password-new") {
		t.Fatalf("after the app: %d %v, want the password", response.StatusCode, err)
	}
	response = visit(http.MethodPost, addressOfForm(t, page), url.Values{"password-new": {testPassword}, "password-confirm": {testPassword}})
	if page, err = io.ReadAll(response.Body); err != nil || !strings.Contains(string(page), `href="`+testPortal+`/"`) {
		t.Errorf("the last page does not lead to the portal: %d %v %s", response.StatusCode, err, page)
	}

	var account struct {
		EmailVerified   bool
		RequiredActions []string
	}
	do(t, a, http.MethodGet, users+"/"+second, nil, &account)
	if !account.EmailVerified || len(account.RequiredActions) != 0 {
		t.Errorf("the account = %+v, want a confirmed address and nothing left to do", account)
	}
	for name, used := range map[string]string{"the used link": link, "the earlier link": earlier} {
		if open(t, browse(t, s), used) != nil {
			t.Errorf("%s opens an account that is set up", name)
		}
	}
	never := func() error { t.Error("the portal was told that the account goes"); return nil }
	if _, err := s.ReplaceInvited(t.Context(), second, anna, never); !errors.Is(err, ErrSetUp) {
		t.Errorf("ReplaceInvited() of an account that is set up: %v, want ErrSetUp", err)
	}
	if ready, err := a.canSignIn(t.Context(), second); err != nil || !ready {
		t.Errorf("the account is gone: %v, %v", ready, err)
	}
	// But whoever set it up from a wrong mailbox does not keep it when the address is corrected.
	corrected := anna
	corrected.Email = "right@example.org"
	third, err := s.ReplaceInvited(t.Context(), second, corrected, nothing)
	if err != nil || third == second {
		t.Fatalf("ReplaceInvited() with another address = %q, %v, want another account than %q", third, err, second)
	}
	if ready, err := a.canSignIn(t.Context(), third); err != nil || ready {
		t.Errorf("the new account is set up: %v, %v", ready, err)
	}
	// It stopped before the portal noted the third one, and is sent again, or the address is corrected once more.
	if again, err := s.ReplaceInvited(t.Context(), second, corrected, nothing); err != nil || again != third {
		t.Errorf("ReplaceInvited() with the same address after it stopped = %q, %v, want %q", again, err, third)
	}
	corrected.Email = "really-right@example.org"
	if again, err := s.ReplaceInvited(t.Context(), second, corrected, nothing); err != nil || again != third {
		t.Errorf("ReplaceInvited() after it stopped = %q, %v, want %q", again, err, third)
	}
	do(t, a, http.MethodGet, users+"/"+third, nil, &account)
	if account.EmailVerified {
		t.Error("the corrected address counts as confirmed")
	}
	// Meanwhile somebody has set up the account that the portal does not know, with a forgotten password.
	do(t, a, http.MethodPut, users+"/"+third+"/reset-password", object{"type": "password", "value": testPassword}, nil)
	fourth, err := s.ReplaceInvited(t.Context(), second, corrected, nothing)
	if err != nil || fourth == third {
		t.Fatalf("ReplaceInvited() after somebody set it up = %q, %v, want another account than %q", fourth, err, third)
	}
	if ready, err := a.canSignIn(t.Context(), fourth); err != nil || ready {
		t.Errorf("the new account is set up: %v, %v", ready, err)
	}
}

func TestAnInvitationTakesNoAccountOfSomebodyElse(t *testing.T) {
	s, a, jane := withJane(t)
	taken := anna
	taken.Username = "jane"
	if _, err := s.AddInvited(t.Context(), taken); !errors.Is(err, ErrUsernameTaken) {
		t.Errorf("her user name: %v, want ErrUsernameTaken", err)
	}
	taken.Email = "jane@example.org"
	if _, err := s.AddInvited(t.Context(), taken); !errors.Is(err, ErrUsernameTaken) {
		t.Errorf("her user name and address: %v, want ErrUsernameTaken", err)
	}
	taken.Username = "anna"
	if _, err := s.AddInvited(t.Context(), taken); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("her address: %v, want ErrEmailTaken", err)
	}
	refused := anna
	refused.GivenName = "<b>"
	if _, err := s.AddInvited(t.Context(), refused); !errors.Is(err, ErrAccountRefused) {
		t.Errorf("a name with signs: %v, want ErrAccountRefused", err)
	}
	var account struct{ FirstName string }
	do(t, a, http.MethodGet, users+"/"+jane, nil, &account)
	if account.FirstName != "Jane" {
		t.Errorf("her name is %q now", account.FirstName)
	}
}

func TestAnInvitationGoesOnWhereItStopped(t *testing.T) {
	s, a, _ := withJane(t)
	first, err := s.AddInvited(t.Context(), anna)
	if err != nil {
		t.Fatal(err)
	}
	corrected := anna
	corrected.GivenName = "Anne"
	if again, err := s.AddInvited(t.Context(), corrected); err != nil || again != first {
		t.Errorf("AddInvited() again = %q, %v, want %q", again, err, first)
	}
	var account struct {
		FirstName, Email string
	}
	do(t, a, http.MethodGet, users+"/"+first, nil, &account)
	if account.FirstName != "Anne" || account.Email != "anna@example.org" {
		t.Errorf("the account = %+v", account)
	}
	refusal := errors.New("somebody signed in")
	if _, err := s.ReplaceInvited(t.Context(), first, anna, func() error { return refusal }); !errors.Is(err, refusal) {
		t.Errorf("ReplaceInvited() = %v, want the refusal", err)
	}
	do(t, a, http.MethodGet, users+"/"+first, nil, &account) // It is still there.
	// It stopped after the earlier account was deleted.
	do(t, a, http.MethodDelete, users+"/"+first, nil, nil)
	if next, err := s.ReplaceInvited(t.Context(), first, anna, nothing); err != nil || next == "" || next == first {
		t.Errorf("ReplaceInvited() = %q, %v, want a new account", next, err)
	}
	other := anna
	other.Email = "other@example.org"
	if _, err := s.AddInvited(t.Context(), other); !errors.Is(err, ErrUsernameTaken) {
		t.Errorf("AddInvited() with another address: %v, want ErrUsernameTaken", err)
	}
}

func TestAMailServerThatDoesNotAnswerIsAnError(t *testing.T) {
	s, a := withMail(t)
	do(t, a, http.MethodPut, "/admin/realms/gopura", object{"smtpServer": object{
		"host": testcontainers.HostInternal, "port": "1", "from": "gopura@example.org",
	}}, nil)
	id, err := s.AddInvited(t.Context(), anna)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SendInvitation(t.Context(), id); err == nil || strings.Contains(err.Error(), "anna") {
		t.Errorf("SendInvitation() = %v, want an error without personal data", err)
	}
	if !slices.Contains(invitationTasks, "VERIFY_EMAIL") {
		t.Error("the invitation does not confirm the address")
	}
}

// Otherwise somebody who opened the link before the account was set up could take it over later.
func TestAnOpenPageOfAnInvitationDoesNotLast(t *testing.T) {
	s, a := withMail(t)
	var realm struct{ AccessCodeLifespanUserAction int }
	do(t, a, http.MethodGet, "/admin/realms/gopura", nil, &realm)
	if realm.AccessCodeLifespanUserAction != 300 {
		t.Errorf("a page lasts %d seconds, want 300", realm.AccessCodeLifespanUserAction)
	}
	id, err := s.AddInvited(t.Context(), anna)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SendInvitation(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	visit := browse(t, s)
	page := open(t, visit, sent(t))
	if page == nil {
		t.Fatal("the link does not open")
	}
	// Only now, because opening the page can take longer than that.
	do(t, a, http.MethodPut, "/admin/realms/gopura", object{"accessCodeLifespanUserAction": 1}, nil)
	time.Sleep(2500 * time.Millisecond)
	key := string(newSecret.FindSubmatch(page)[1])
	visit(http.MethodPost, addressOfForm(t, page), url.Values{"totp": {codeOf(key)}, "totpSecret": {key}, "userLabel": {"Phone"}})
	var credentials []object
	do(t, a, http.MethodGet, users+"/"+id+"/credentials", nil, &credentials)
	if len(credentials) != 0 {
		t.Errorf("a page that was open for too long still sets up %v", credentials)
	}
}

func TestAChangeOfAnAccountLeavesTheRest(t *testing.T) {
	s, a, jane := withJane(t)
	do(t, a, http.MethodPut, users+"/"+jane, object{"emailVerified": true, "attributes": object{"locale": []string{"hu"}}}, nil)
	other, err := s.AddInvited(t.Context(), anna)
	if err != nil {
		t.Fatal(err)
	}
	read := func() (account struct {
		Username, FirstName, LastName, Email string
		EmailVerified, Enabled               bool
		Attributes                           map[string][]string
	},
	) {
		do(t, a, http.MethodGet, users+"/"+jane, nil, &account)
		return account
	}
	before := read()
	person := NewPerson{Username: before.Username, Email: strings.ToUpper(before.Email), GivenName: "Janet", FamilyName: "Szűcs-Őri"}
	if err := s.EditPerson(t.Context(), jane, person); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after.FirstName != "Janet" || after.LastName != "Szűcs-Őri" || after.Username != before.Username || !after.Enabled ||
		!after.EmailVerified || len(after.Attributes["locale"]) != 1 {
		t.Errorf("the account = %+v, before %+v", after, before)
	}
	if ready, err := a.canSignIn(t.Context(), jane); err != nil || !ready {
		t.Errorf("the password is gone: %v, %v", ready, err)
	}
	person.Email = "janet@example.org"
	if err := s.EditPerson(t.Context(), jane, person); err != nil {
		t.Fatal(err)
	}
	if after := read(); after.Email != "janet@example.org" || after.EmailVerified {
		t.Errorf("the account = %+v, want the new address, not confirmed", after)
	}
	person.Email = anna.Email
	if err := s.EditPerson(t.Context(), jane, person); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("the address of somebody else: %v, want ErrEmailTaken", err)
	}
	person.Email, person.GivenName = "janet@example.org", "<b>"
	if err := s.EditPerson(t.Context(), jane, person); !errors.Is(err, ErrAccountRefused) {
		t.Errorf("a name with signs: %v, want ErrAccountRefused", err)
	}
	if err := s.EditPerson(t.Context(), "0194d3a0-0000-7000-8000-000000000000", person); !errors.Is(err, ErrNoAccount) {
		t.Errorf("nobody: %v, want ErrNoAccount", err)
	}
	moved := anna
	moved.Email = "janet@example.org"
	never := func() error { t.Error("the portal was told that the account goes"); return nil }
	if _, err := s.ReplaceInvited(t.Context(), other, moved, never); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("ReplaceInvited() with her address: %v, want ErrEmailTaken", err)
	}
}
