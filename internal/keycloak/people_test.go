package keycloak

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aafeher/gopura/internal/config"
)

const startPassword = "start-password-of-tests"

var anna = NewPerson{
	Username: "anna", Email: "anna@example.org", GivenName: "Anna", FamilyName: "Szabó-Kovács",
	StartPassword: config.NewSecret(startPassword),
}

func TestAStartPasswordOnlyLeadsToANewOne(t *testing.T) {
	s, a, _ := withJane(t)
	id, added, err := s.AddPerson(t.Context(), anna)
	if err != nil || !added || id == "" {
		t.Fatalf("AddPerson() = %q, %v, %v", id, added, err)
	}
	var user struct {
		Username, Email, FirstName, LastName string
		Enabled                              bool
	}
	do(t, a, http.MethodGet, "/admin/realms/gopura/users/"+id, nil, &user)
	if user.Username != "anna" || user.Email != "anna@example.org" || user.FirstName != "Anna" || user.LastName != "Szabó-Kovács" || !user.Enabled {
		t.Errorf("the account = %+v", user)
	}

	address, _, err := s.BeginSignIn(t.Context(), "en", "", false)
	if err != nil {
		t.Fatal(err)
	}
	visit := browse(t, s)
	page := visit(http.MethodGet, address, nil)
	page = visit(http.MethodPost, form(t, page), url.Values{"username": {"anna"}, "password": {startPassword}})
	if location := page.Header.Get("Location"); !strings.Contains(location, "CONFIGURE_TOTP") {
		t.Errorf("after the start password: %d %q, want the second factor", page.StatusCode, location)
	}
	var credentials []struct{ Type string }
	do(t, a, http.MethodGet, "/admin/realms/gopura/users/"+id+"/credentials", nil, &credentials)
	var actions struct{ RequiredActions []string }
	do(t, a, http.MethodGet, "/admin/realms/gopura/users/"+id, nil, &actions)
	if len(credentials) != 1 || !slices.Contains(actions.RequiredActions, "UPDATE_PASSWORD") {
		t.Errorf("credentials %v, tasks %v, want one password that must be changed", credentials, actions.RequiredActions)
	}
}

func TestAnAccountThatExistsIsNotChanged(t *testing.T) {
	s, a, jane := withJane(t)
	same := anna
	same.Username, same.GivenName = "jane", "Janet"
	id, added, err := s.AddPerson(t.Context(), same)
	if err != nil || added || id != jane {
		t.Errorf("AddPerson() = %q, %v, %v, want %q and false", id, added, err, jane)
	}
	var user struct {
		FirstName       string
		RequiredActions []string
	}
	do(t, a, http.MethodGet, "/admin/realms/gopura/users/"+jane, nil, &user)
	if user.FirstName != "Jane" || len(user.RequiredActions) != 0 {
		t.Errorf("the account changed: %+v", user)
	}
}

func TestAnAddressOfSomebodyElseIsRefused(t *testing.T) {
	s, _, _ := withJane(t)
	same := anna
	same.Email = "jane@example.org"
	_, added, err := s.AddPerson(t.Context(), same)
	if err == nil || added || !strings.Contains(err.Error(), "another account has this e-mail address") {
		t.Errorf("AddPerson() = %v, %v, want an error about the address", added, err)
	}
	if err != nil && strings.Contains(err.Error(), "jane") {
		t.Errorf("error %q contains personal data", err)
	}
}

// A part of a name must not find somebody else.
func TestOnlyTheWholeUserNameCounts(t *testing.T) {
	s, _, jane := withJane(t)
	other := anna
	other.Username = "jan"
	id, added, err := s.AddPerson(t.Context(), other)
	if err != nil || !added || id == jane {
		t.Errorf("AddPerson() = %q, %v, %v, want a new account", id, added, err)
	}
}

func TestWhoeverIsDisabledIsOutEverywhere(t *testing.T) {
	s, a := withMail(t)
	jane, err := a.userID(t.Context(), "jane")
	if err != nil {
		t.Fatal(err)
	}
	person := signInJane(t, s)
	invited, err := s.AddInvited(t.Context(), anna)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SendInvitation(t.Context(), invited); err != nil {
		t.Fatal(err)
	}
	link := sent(t)
	for range 2 { // It can be repeated.
		for _, id := range []string{jane, invited} {
			if err := s.SetEnabled(t.Context(), id, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.RenewSession(t.Context(), person.RefreshToken.Reveal()); !errors.Is(err, ErrSessionOver) {
		t.Errorf("her session: %v, want ErrSessionOver", err)
	}
	var sessions []object
	do(t, a, http.MethodGet, users+"/"+jane+"/sessions", nil, &sessions)
	if len(sessions) != 0 {
		t.Errorf("%d sessions are open", len(sessions))
	}
	if open(t, browse(t, s), link) != nil {
		t.Error("the invitation still opens the account")
	}
	if err := s.SendInvitation(t.Context(), invited); err == nil {
		t.Error("an invitation went to somebody who is disabled")
	}
	address, _, err := s.BeginSignIn(t.Context(), "en", "", false)
	if err != nil {
		t.Fatal(err)
	}
	visitor := browse(t, s)
	page := visitor(http.MethodPost, form(t, visitor(http.MethodGet, address, nil)), url.Values{"username": {"jane"}, "password": {testPassword}})
	if content, err := io.ReadAll(page.Body); err != nil || strings.Contains(string(content), `name="otp"`) || page.StatusCode == http.StatusFound {
		t.Errorf("her password still counts: %d, %v", page.StatusCode, err)
	}

	var account struct {
		FirstName, Email string
		Enabled          bool
	}
	if err := s.SetEnabled(t.Context(), jane, true); err != nil {
		t.Fatal(err)
	}
	do(t, a, http.MethodGet, users+"/"+jane, nil, &account)
	if !account.Enabled || account.FirstName != "Jane" || account.Email != "jane@example.org" {
		t.Errorf("the account = %+v, want it as it was", account)
	}
	signInJane(t, s)
	if id, err := s.FindAccount(t.Context(), "jane", "Jane@example.org"); err != nil || id != jane {
		t.Errorf("FindAccount() = %q, %v, want %q", id, err, jane)
	}
	for username, email := range map[string]string{"jane": "other@example.org", "jan": "jane@example.org"} {
		if id, err := s.FindAccount(t.Context(), username, email); !errors.Is(err, ErrNoAccount) {
			t.Errorf("FindAccount(%s, %s) = %q, %v, want ErrNoAccount", username, email, id, err)
		}
	}
	for _, enabled := range []bool{true, false} {
		if err := s.SetEnabled(t.Context(), "0194d3a0-0000-7000-8000-000000000000", enabled); !errors.Is(err, ErrNoAccount) {
			t.Errorf("nobody: %v, want ErrNoAccount", err)
		}
	}
}
