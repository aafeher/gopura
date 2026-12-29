package keycloak

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// InvitationLifetime is how long the link in an invitation works.
const InvitationLifetime = 3 * 24 * time.Hour

var (
	// ErrUsernameTaken means that somebody else has this user name.
	ErrUsernameTaken = errors.New("the user name is taken")
	// ErrEmailTaken means that somebody else has this e-mail address.
	ErrEmailTaken = errors.New("the e-mail address is taken")
	// ErrAccountRefused means that the engine does not accept a name or the address.
	ErrAccountRefused = errors.New("the sign-in engine does not accept these names or this address")
	// ErrSetUp means that the person can sign in already, so nobody may start again with a link.
	ErrSetUp = errors.New("the account is set up already")
)

// The tasks behind an invitation. The first one says that whoever opens the link reads this mailbox.
var invitationTasks = []string{"VERIFY_EMAIL", "CONFIGURE_TOTP", "UPDATE_PASSWORD"}

// The kinds of credentials with which somebody can sign in. An authenticator app alone is not enough.
var signInCredentials = []string{"password", "webauthn-passwordless"}

// AddInvited makes an account in which nobody can sign in yet, and returns its ID. If an earlier attempt stopped halfway,
// it returns the account of that one. A start password is ignored.
func (s *Service) AddInvited(ctx context.Context, person NewPerson) (string, error) {
	own, err := s.signIn(ctx)
	if err != nil {
		return "", err
	}
	return own.addInvited(ctx, person)
}

// ReplaceInvited makes a new account in the place of one that nobody has set up, and returns its ID. The engine cannot
// take back a link that it has sent, but a link belongs to one account: without it, it opens nothing. Before the earlier
// account goes, begin notes that. If it fails, everything stays as it is.
func (s *Service) ReplaceInvited(ctx context.Context, id string, person NewPerson, begin func() error) (string, error) {
	own, err := s.signIn(ctx)
	if err != nil {
		return "", err
	}
	ready, err := own.canSignIn(ctx, id)
	switch {
	case err != nil && !isStatus(err, http.StatusNotFound): // Not found: an earlier attempt stopped halfway.
		return "", err
	case ready:
		return "", ErrSetUp
	}
	if err := begin(); err != nil {
		return "", err
	}
	if err := own.call(ctx, http.MethodDelete, users+"/"+url.PathEscape(id), nil, nil); err != nil && !isStatus(err, http.StatusNotFound) {
		return "", err
	}
	return own.addInvited(ctx, person)
}

// SendInvitation sends the e-mail with the link.
func (s *Service) SendInvitation(ctx context.Context, id string) error {
	own, err := s.signIn(ctx)
	if err != nil {
		return err
	}
	query := url.Values{"client_id": {portalClient}, "lifespan": {strconv.Itoa(int(InvitationLifetime.Seconds()))}}
	return own.call(ctx, http.MethodPut, users+"/"+url.PathEscape(id)+"/execute-actions-email?"+query.Encode(), invitationTasks, nil)
}

func (s *session) addInvited(ctx context.Context, person NewPerson) (string, error) {
	account := object{
		"username": person.Username, "email": person.Email, "firstName": person.GivenName, "lastName": person.FamilyName, "enabled": true,
	}
	err := s.call(ctx, http.MethodPost, users, account, nil)
	switch {
	case isStatus(err, http.StatusBadRequest):
		return "", fmt.Errorf("%w: %w", ErrAccountRefused, err)
	case isStatus(err, http.StatusConflict):
		return s.takeOver(ctx, person, account)
	case err != nil:
		return "", err
	}
	id, err := s.userID(ctx, person.Username)
	if err == nil && id == "" {
		err = errors.New("an account is missing that was just there")
	}
	return id, err
}

// takeOver returns the account that has the names already, if it is one of ours that nobody has set up.
func (s *session) takeOver(ctx context.Context, person NewPerson, account object) (string, error) {
	id, err := s.userID(ctx, person.Username)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", ErrEmailTaken
	}
	path := users + "/" + url.PathEscape(id)
	var present struct {
		Email   string `json:"email"`
		Enabled bool   `json:"enabled"`
	}
	if err := s.call(ctx, http.MethodGet, path, nil, &present); err != nil {
		return "", err
	}
	ready, err := s.canSignIn(ctx, id)
	if err != nil {
		return "", err
	}
	if ready || !present.Enabled || !strings.EqualFold(present.Email, person.Email) {
		return "", ErrUsernameTaken
	}
	return id, s.call(ctx, http.MethodPut, path, account, nil)
}

// canSignIn says whether the person has something to sign in with.
func (s *session) canSignIn(ctx context.Context, id string) (bool, error) {
	var credentials []struct {
		Type string `json:"type"`
	}
	if err := s.call(ctx, http.MethodGet, users+"/"+url.PathEscape(id)+"/credentials", nil, &credentials); err != nil {
		return false, err
	}
	for _, credential := range credentials {
		if slices.Contains(signInCredentials, credential.Type) {
			return true, nil
		}
	}
	return false, nil
}
