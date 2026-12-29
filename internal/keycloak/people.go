package keycloak

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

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

// EditPerson changes the names and the address of an account. Nobody has confirmed a new address yet. If the account does
// not exist, the error is ErrNoAccount.
func (s *Service) EditPerson(ctx context.Context, id string, person NewPerson) error {
	own, err := s.signIn(ctx)
	if err != nil {
		return err
	}
	path := users + "/" + url.PathEscape(id)
	var present struct {
		Email string `json:"email"`
	}
	if err := own.call(ctx, http.MethodGet, path, nil, &present); isStatus(err, http.StatusNotFound) {
		return ErrNoAccount
	} else if err != nil {
		return err
	}
	// What is not named here stays as it is.
	account := object{"firstName": person.GivenName, "lastName": person.FamilyName, "email": person.Email}
	if !strings.EqualFold(present.Email, person.Email) {
		account["emailVerified"] = false
	}
	err = own.call(ctx, http.MethodPut, path, account, nil)
	switch {
	case isStatus(err, http.StatusBadRequest):
		return fmt.Errorf("%w: %w", ErrAccountRefused, err)
	case isStatus(err, http.StatusConflict):
		return ErrEmailTaken
	}
	return err
}

// emailTaken says whether somebody else has the address. An account with the own user name is not somebody else: it is left
// from an attempt that stopped halfway.
func (s *session) emailTaken(ctx context.Context, person NewPerson, id string) (bool, error) {
	var found []struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	query := url.Values{"email": {person.Email}, "exact": {"true"}, "briefRepresentation": {"true"}}
	if err := s.call(ctx, http.MethodGet, users+"?"+query.Encode(), nil, &found); err != nil {
		return false, err
	}
	for _, user := range found {
		if user.ID != id && user.Username != person.Username {
			return true, nil
		}
	}
	return false, nil
}

// FindAccount returns the ID of the account with this user name and this address. Without one the error is ErrNoAccount.
func (s *Service) FindAccount(ctx context.Context, username, email string) (string, error) {
	own, err := s.signIn(ctx)
	if err != nil {
		return "", err
	}
	var found []struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Email    string `json:"email"`
	}
	query := url.Values{"username": {username}, "exact": {"true"}, "briefRepresentation": {"true"}}
	if err := own.call(ctx, http.MethodGet, users+"?"+query.Encode(), nil, &found); err != nil {
		return "", err
	}
	for _, user := range found {
		if user.Username == username && strings.EqualFold(user.Email, email) {
			return user.ID, nil
		}
	}
	return "", ErrNoAccount
}

// SetEnabled lets somebody sign in, or no longer. Whoever may not is signed out everywhere. It can be repeated. If the
// account does not exist, the error is ErrNoAccount.
func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool) error {
	own, err := s.signIn(ctx)
	if err != nil {
		return err
	}
	path := users + "/" + url.PathEscape(id)
	// What is not named here stays as it is.
	err = own.call(ctx, http.MethodPut, path, object{"enabled": enabled}, nil)
	if err == nil && !enabled {
		// Afterwards, so that no session begins in between.
		err = own.call(ctx, http.MethodPost, path+"/logout", nil, nil)
	}
	if isStatus(err, http.StatusNotFound) {
		return ErrNoAccount
	}
	return err
}
