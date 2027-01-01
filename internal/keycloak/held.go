package keycloak

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// ErrStillHeld means that an account keeps a role because another role contains it.
var ErrStillHeld = errors.New("the role comes from another role")

// Held is a role that an account has in an application.
type Held struct{ AccountID, Username, ApplicationID, RoleKey string }

const (
	// So many accounts come with one request.
	accountsPage = 200
	// A token lasts five minutes.
	tokenAge = 2 * time.Minute
)

// Held returns every role that somebody really has in these applications, whatever gave it: the group of the role, another
// group, another role, or somebody who has given it to the account itself. It looks at all accounts, and at the ones that
// are expected. Accounts is how many there are.
func (s *Service) Held(ctx context.Context, expected, applications []string) (held []Held, accounts int, err error) {
	own, err := s.signIn(ctx)
	if err != nil {
		return nil, 0, err
	}
	signedIn := time.Now()
	names := map[string]string{}
	for first := 0; ; first += accountsPage {
		var page []struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		}
		query := url.Values{"first": {strconv.Itoa(first)}, "max": {strconv.Itoa(accountsPage)}, "briefRepresentation": {"true"}}
		if err := own.call(ctx, http.MethodGet, users+"?"+query.Encode(), nil, &page); err != nil {
			return nil, 0, err
		}
		for _, account := range page {
			names[account.ID] = account.Username
		}
		if len(page) < accountsPage {
			break
		}
	}
	// The accounts of services are in no list.
	var services []struct {
		ID      string `json:"id"`
		Service bool   `json:"serviceAccountsEnabled"`
	}
	if err := own.call(ctx, http.MethodGet, clients, nil, &services); err != nil {
		return nil, 0, err
	}
	for _, client := range services {
		if !client.Service {
			continue
		}
		var account struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		}
		err := own.call(ctx, http.MethodGet, clients+"/"+url.PathEscape(client.ID)+"/service-account-user", nil, &account)
		if isStatus(err, http.StatusNotFound) {
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		names[account.ID] = account.Username
	}
	accounts = len(names)
	// If an account disappears meanwhile, the next page begins too late, and another one is not in the list.
	for _, id := range expected {
		if _, ok := names[id]; !ok {
			names[id] = ""
		}
	}
	for id, username := range names {
		for _, application := range applications {
			if time.Since(signedIn) > tokenAge {
				if own, err = s.signIn(ctx); err != nil {
					return nil, 0, err
				}
				signedIn = time.Now()
			}
			var roles []struct {
				Name string `json:"name"`
			}
			err := own.call(ctx, http.MethodGet, users+"/"+url.PathEscape(id)+"/role-mappings/clients/"+application+"/composite", nil, &roles)
			if isStatus(err, http.StatusNotFound) {
				continue // Without the account or the application nobody has the role.
			}
			if err != nil {
				return nil, 0, err
			}
			for _, role := range roles {
				held = append(held, Held{AccountID: id, Username: username, ApplicationID: application, RoleKey: role.Name})
			}
		}
	}
	return held, accounts, nil
}

// TakeRole takes a role from an account that somebody has given to it in the engine, directly or through a group, and signs it
// out everywhere. If the portal knows the person, the group of the role itself stays as it is, and so does every other group of
// the portal. It can be repeated. The error is ErrStillHeld if another role contains this one.
func (s *Service) TakeRole(ctx context.Context, userID, applicationID string, role Role, known bool) error {
	own, err := s.signIn(ctx)
	if err != nil {
		return err
	}
	type mapping struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	ofApplication := "/role-mappings/clients/" + applicationID
	mapped := func(path string) (*mapping, error) {
		var roles []mapping
		err := own.call(ctx, http.MethodGet, path, nil, &roles)
		if isStatus(err, http.StatusNotFound) {
			return nil, nil //nolint:nilnil // Whatever is gone gives no role.
		}
		for _, one := range roles {
			if one.Name == role.Key {
				return &one, err
			}
		}
		return nil, err
	}
	remove := func(path string, body any) error {
		if err := own.call(ctx, http.MethodDelete, path, body, nil); err != nil && !isStatus(err, http.StatusNotFound) {
			return err
		}
		return nil
	}

	user := users + "/" + url.PathEscape(userID)
	found, err := mapped(user + ofApplication)
	if err == nil && found != nil {
		err = remove(user+ofApplication, []mapping{*found})
	}
	if err != nil {
		return err
	}
	type group struct {
		ID         string              `json:"id"`
		ParentID   string              `json:"parentId"`
		Attributes map[string][]string `json:"attributes"`
	}
	var joined []group
	err = own.call(ctx, http.MethodGet, user+"/groups?briefRepresentation=false", nil, &joined)
	if isStatus(err, http.StatusNotFound) {
		return nil // Nobody can sign in with it any more.
	}
	if err != nil {
		return err
	}
	ours := false
	for _, member := range joined {
		// A group gives what the groups above it give too.
		for around := member; ; {
			found, err := mapped(groups + "/" + around.ID + ofApplication)
			if err != nil {
				return err
			}
			owner := around.Attributes[roleAttribute]
			switch {
			case found == nil:
			case known && role.ID != "" && slices.Equal(owner, []string{role.ID}):
				ours = true // Another job looks after it.
			case len(owner) > 0 && !slices.Equal(owner, []string{role.ID}), known && len(member.Attributes[roleAttribute]) > 0:
				// Somebody has added the role to the group of another one, whose members keep that one.
				err = remove(groups+"/"+around.ID+ofApplication, []mapping{*found})
			default:
				err = remove(user+"/groups/"+member.ID, nil)
			}
			if err != nil {
				return err
			}
			if around.ParentID == "" {
				break
			}
			above := group{}
			err = own.call(ctx, http.MethodGet, groups+"/"+url.PathEscape(around.ParentID), nil, &above)
			if isStatus(err, http.StatusNotFound) {
				break
			}
			if err != nil {
				return err
			}
			around = above
		}
	}
	err = own.call(ctx, http.MethodPost, user+"/logout", nil, nil)
	if isStatus(err, http.StatusNotFound) {
		return nil
	}
	if err != nil || ours {
		return err
	}
	if found, err = mapped(user + ofApplication + "/composite"); err == nil && found != nil {
		return ErrStillHeld
	}
	return err
}
