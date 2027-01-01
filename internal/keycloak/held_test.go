package keycloak

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

func heldBy(t *testing.T, s *Service, expected []string, applications ...string) []string {
	t.Helper()
	held, accounts, err := s.Held(t.Context(), expected, applications)
	if err != nil || accounts == 0 {
		t.Fatalf("Held() = %v, %d, %v", held, accounts, err)
	}
	var all []string
	for _, one := range held {
		all = append(all, fmt.Sprintf("%s %s %s", one.Username, one.ApplicationID, one.RoleKey))
	}
	slices.Sort(all)
	return all
}

// Somebody can give a role in the engine in several ways. Every one of them is seen, and can be taken back.
func TestWhatSomebodyReallyHas(t *testing.T) {
	s, a, jane := withJane(t)
	w := wiki()
	setUp(t, s, w)
	viewer, editor := w.Roles[0], w.Roles[1]
	want := func(what string, want ...string) {
		t.Helper()
		if got := heldBy(t, s, []string{jane, shopID}, wikiID, shopID); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	want("nothing yet")
	if err := s.JoinRole(t.Context(), jane, w.Key, viewer); err != nil {
		t.Fatal(err)
	}
	own := "jane " + wikiID + " " + viewer.Key
	want("the role of the portal", own)

	var role object
	do(t, a, http.MethodGet, clients+"/"+wikiID+"/roles/"+editor.Key, nil, &role)
	given := "jane " + wikiID + " " + editor.Key
	take := func(known bool, role Role) {
		t.Helper()
		for range 2 { // It can be repeated.
			if err := s.TakeRole(t.Context(), jane, wikiID, role, known); err != nil {
				t.Fatal(err)
			}
		}
	}

	do(t, a, http.MethodPost, users+"/"+jane+"/role-mappings/clients/"+wikiID, []object{role}, nil)
	want("given to the account", given, own)
	take(true, editor)
	want("taken from the account", own)

	do(t, a, http.MethodPost, groups, object{"name": "friends"}, nil)
	var found []object
	do(t, a, http.MethodGet, groups+"?search=friends", nil, &found)
	friends := found[0]["id"].(string)
	do(t, a, http.MethodPost, groups+"/"+friends+"/role-mappings/clients/"+wikiID, []object{role}, nil)
	join(t, a, jane, friends)
	want("through another group", given, own)
	take(true, editor)
	want("out of the other group", own)

	do(t, a, http.MethodPost, groups+"/"+friends+"/children", object{"name": "close"}, nil)
	do(t, a, http.MethodGet, groups+"/"+friends+"/children", nil, &found)
	closer := found[0]["id"].(string)
	join(t, a, jane, closer)
	want("through the group above", given, own)
	take(true, editor)
	want("out of the group below", own)

	// Whoever has the one role does not lose it because somebody has added the other one to its group.
	do(t, a, http.MethodGet, groups+"?exact=true&search="+url.QueryEscape(w.Key+":"+viewer.Key), nil, &found)
	ours := found[0]["id"].(string)
	for _, unknown := range []bool{false, true} {
		do(t, a, http.MethodPost, groups+"/"+ours+"/role-mappings/clients/"+wikiID, []object{role}, nil)
		want("through the group of another role", given, own)
		added := editor
		if unknown {
			added.ID = ""
		}
		take(true, added)
		want("only the addition is gone", own)
	}

	var realm object
	do(t, a, http.MethodPost, "/admin/realms/gopura/roles", object{"name": "everything"}, nil)
	do(t, a, http.MethodPost, "/admin/realms/gopura/roles/everything/composites", []object{role}, nil)
	do(t, a, http.MethodGet, "/admin/realms/gopura/roles/everything", nil, &realm)
	do(t, a, http.MethodPost, users+"/"+jane+"/role-mappings/realm", []object{realm}, nil)
	want("through another role", given, own)
	if err := s.TakeRole(t.Context(), jane, wikiID, editor, true); !errors.Is(err, ErrStillHeld) {
		t.Errorf("through another role: %v", err)
	}
	do(t, a, http.MethodDelete, users+"/"+jane+"/role-mappings/realm", []object{realm}, nil)

	do(t, a, http.MethodPost, clients, object{"clientId": "robot", "serviceAccountsEnabled": true, "publicClient": false}, nil)
	do(t, a, http.MethodGet, clients+"?clientId=robot", nil, &found)
	robot := found[0]["id"].(string)
	var account object
	do(t, a, http.MethodGet, clients+"/"+robot+"/service-account-user", nil, &account)
	do(t, a, http.MethodPost, users+"/"+account["id"].(string)+"/role-mappings/clients/"+wikiID, []object{role}, nil)
	want("the account of a service", own, "service-account-robot "+wikiID+" "+editor.Key)
	if err := s.TakeRole(t.Context(), account["id"].(string), wikiID, editor, false); err != nil {
		t.Error(err)
	}
	want("nothing for the service", own)

	take(true, viewer)
	want("the group of the portal stays", own)
	take(false, viewer)
	want("and goes if the portal does not know the person")
	if err := s.TakeRole(t.Context(), shopID, wikiID, viewer, false); err != nil {
		t.Errorf("without an account: %v", err)
	}
}
