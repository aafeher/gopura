// Package keycloak is the only one that talks to Keycloak, the sign-in engine.
package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// More than any answer that the portal asks for.
const maxAnswer = 8 << 20

// object is a JSON object of the engine. Settings are compared by name, so they need no types of their own.
type object = map[string]any

// client sends requests to the engine.
type client struct {
	address string
	http    *http.Client
}

func newClient(address string) *client {
	return &client{
		address: strings.TrimRight(address, "/"),
		http: &http.Client{
			// Its own, so that no variable of the environment sends the requests through a proxy.
			Transport: &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: time.Minute},
			Timeout:   30 * time.Second,
			// A redirect could carry the token elsewhere, and the engine never needs one here.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// statusError is an answer that is not a success.
type statusError struct {
	action string
	status int
	reason string
}

func (e *statusError) Error() string {
	text := fmt.Sprintf("%s: the sign-in engine answered %d", e.action, e.status)
	if e.reason != "" {
		text += " " + e.reason
	}
	return text
}

func isStatus(err error, status int) bool {
	e, ok := errors.AsType[*statusError](err)
	return ok && e.status == status
}

// send makes a request and reads the answer into out, unless out is nil.
func (c *client) send(ctx context.Context, method, path, contentType, token string, body io.Reader, out any) error {
	// Without the query, which may contain a name.
	name, _, _ := strings.Cut(path, "?")
	action := method + " " + name
	request, err := http.NewRequestWithContext(ctx, method, c.address+path, body)
	if err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		// Without the address, which can contain a name.
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err
		}
		// And without the port of this side: it differs every time, and the log names each reason once.
		if e, ok := errors.AsType[*net.OpError](err); ok {
			err = fmt.Errorf("%s: %w", e.Op, e.Err)
		}
		return fmt.Errorf("reach the sign-in engine: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return fmt.Errorf("%s: read the answer: %w", action, err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return &statusError{action: action, status: response.StatusCode, reason: reason(content)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(content, out); err != nil {
		return fmt.Errorf("%s: understand the answer: %w", action, err)
	}
	return nil
}

// reason takes the code of the error from an answer, and nothing else: its texts can repeat what was sent.
func reason(content []byte) string {
	var answer struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(content, &answer) != nil || len(answer.Error) > 100 {
		return ""
	}
	return answer.Error
}

// token signs in at a realm.
func (c *client) token(ctx context.Context, realm string, form url.Values) (string, error) {
	var answer struct {
		AccessToken string `json:"access_token"`
	}
	err := c.send(ctx, http.MethodPost, "/realms/"+realm+"/protocol/openid-connect/token",
		"application/x-www-form-urlencoded", "", strings.NewReader(form.Encode()), &answer)
	if err != nil {
		return "", err
	}
	if answer.AccessToken == "" {
		return "", errors.New("sign in at the sign-in engine: the answer has no token")
	}
	return answer.AccessToken, nil
}

// issuer returns the name that the realm has in tokens. It is the address for browsers, not the one used here.
func (c *client) issuer(ctx context.Context, realm string) (string, error) {
	var answer struct {
		Issuer string `json:"issuer"`
	}
	if err := c.send(ctx, http.MethodGet, "/realms/"+realm+"/.well-known/openid-configuration", "", "", nil, &answer); err != nil {
		return "", err
	}
	return answer.Issuer, nil
}

// session makes requests with the rights of one account.
type session struct {
	client *client
	token  string
}

func (s *session) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	contentType := ""
	if in != nil {
		content, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		body, contentType = bytes.NewReader(content), "application/json"
	}
	return s.client.send(ctx, method, path, contentType, s.token, body, out)
}

// clientID returns the internal ID of a client, or "" if there is none with that name.
func (s *session) clientID(ctx context.Context, realm, name string) (string, error) {
	var found []struct {
		ID       string `json:"id"`
		ClientID string `json:"clientId"`
	}
	path := "/admin/realms/" + realm + "/clients?clientId=" + url.QueryEscape(name)
	if err := s.call(ctx, http.MethodGet, path, nil, &found); err != nil {
		return "", err
	}
	for _, c := range found {
		if c.ClientID == name {
			return c.ID, nil
		}
	}
	return "", nil
}
