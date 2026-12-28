package keycloak

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aafeher/gopura/internal/config"
)

const startPassword = "a1b2c3-d4e5f6-a7b8c9-d0e1f2" //nolint:gosec // Only for the tests.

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

	address, _, err := s.BeginSignIn(t.Context(), "en", "")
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
