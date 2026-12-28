package keycloak

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/aafeher/gopura/internal/config"
)

const users = "/admin/realms/" + realm + "/users"

// NewPerson is somebody who gets an account.
type NewPerson struct {
	Username, Email, GivenName, FamilyName string
	// StartPassword works once: at the first sign-in the person chooses another one.
	StartPassword config.Secret
}

// AddPerson makes an account and returns its ID. If the user name exists already, it returns that account with false, and
// leaves it as it is, with its password.
func (s *Service) AddPerson(ctx context.Context, person NewPerson) (id string, added bool, err error) {
	own, err := s.signIn(ctx)
	if err != nil {
		return "", false, err
	}
	if id, err = own.userID(ctx, person.Username); err != nil || id != "" {
		return id, false, err
	}
	err = own.call(ctx, http.MethodPost, users, object{
		"username": person.Username, "email": person.Email, "firstName": person.GivenName, "lastName": person.FamilyName,
		"enabled":     true,
		"credentials": []object{{"type": "password", "value": person.StartPassword.Reveal(), "temporary": true}},
	}, nil)
	if isStatus(err, http.StatusConflict) {
		// Perhaps somebody else was faster, for example a second portal.
		if id, again := own.userID(ctx, person.Username); again != nil || id != "" {
			return id, false, again
		}
		return "", false, fmt.Errorf("another account has this e-mail address: %w", err)
	}
	if err != nil {
		return "", false, err
	}
	if id, err = own.userID(ctx, person.Username); err == nil && id == "" {
		err = errors.New("an account is missing that was just there")
	}
	return id, err == nil, err
}

// userID returns the ID of an account, or "" if there is none with exactly this user name.
func (s *session) userID(ctx context.Context, username string) (string, error) {
	var found []struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	query := url.Values{"username": {username}, "exact": {"true"}, "briefRepresentation": {"true"}}
	if err := s.call(ctx, http.MethodGet, users+"?"+query.Encode(), nil, &found); err != nil {
		return "", err
	}
	for _, user := range found {
		if user.Username == username {
			return user.ID, nil
		}
	}
	return "", nil
}
