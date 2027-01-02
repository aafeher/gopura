package keycloak

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/aafeher/gopura/internal/config"
)

// How long a session lasts without use, and in total. The engine and the portal keep the same limits.
const (
	SessionIdle     = 30 * time.Minute
	SessionLifetime = 10 * time.Hour
)

var (
	// ErrStaleAnswer means that an answer does not belong to a sign-in that this browser began, or came too late.
	ErrStaleAnswer = errors.New("the answer belongs to no sign-in of this browser")
	// ErrSessionOver means that the engine works, and that the session has ended there.
	ErrSessionOver = errors.New("the session has ended in the sign-in engine")
)

const (
	realmPath    = "/realms/" + realm
	protocolPath = realmPath + "/protocol/openid-connect"
)

// Task is something that a person changes in the engine, on the way through a sign-in.
type Task string

const (
	TaskPassword      Task = "password"
	TaskAuthenticator Task = "authenticator"
	TaskPasskey       Task = "passkey"
)

// actions are the names of the tasks in the engine. If the last sign-in is too old, it asks for
// the password and the second factor again: see recently.
var actions = map[Task]string{ //nolint:gosec // Names, not passwords.
	TaskPassword:      "UPDATE_PASSWORD",
	TaskAuthenticator: "CONFIGURE_TOTP",
	TaskPasskey:       "webauthn-register-passwordless",
}

// Outcome says how a task ended. Without a task it is empty.
type Outcome string

const (
	OutcomeDone      Outcome = "done"
	OutcomeCancelled Outcome = "cancelled"
	OutcomeFailed    Outcome = "failed"
	// OutcomeUnknown is for a task that may have changed something, but whose answer got lost.
	OutcomeUnknown Outcome = "unknown"
)

// outcomeOf reads the word of the engine for how a task ended.
func outcomeOf(task Task, status string) Outcome {
	switch {
	case task == "":
		return ""
	case status == "success":
		return OutcomeDone
	case status == "cancelled":
		return OutcomeCancelled
	default:
		return OutcomeFailed
	}
}

// Attempt is a sign-in that has begun. Only the browser that began it may bring it back.
type Attempt struct {
	State, Nonce, Verifier string
	Task                   Task
	// Again says that the person has to prove who they are, even if the engine knows them.
	Again bool
}

// Answer is what the engine sends back through the browser. Nothing in it can be trusted.
type Answer struct {
	State, Code, Issuer, Error, TaskStatus string
}

// SignedIn is a person who has proved who they are.
type SignedIn struct {
	UserID, Username, Email, DisplayName, GivenName, FamilyName string
	// SessionID is the session in the engine, and RefreshToken the way to ask for it.
	SessionID    string
	RefreshToken config.Secret
	// At is when the person proved it. That can be before this sign-in.
	At time.Time
	// Outcome is that of the task in the attempt.
	Outcome Outcome
}

// newVerifier checks the tokens for the portal: who signed them, for whom, and until when.
func newVerifier(c *client, issuer string, now func() time.Time) *oidc.IDTokenVerifier {
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), c.http), c.address+protocolPath+"/certs")
	return oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: portalClient, SupportedSigningAlgs: []string{oidc.ES256}, Now: now})
}

func random() string {
	content := make([]byte, 32)
	_, _ = rand.Read(content) // It never fails.
	return encode(content)
}

// BeginSignIn returns the address of the sign-in page. It asks the engine first, because without it the browser would
// show an error of the proxy. The page appears in the given language, or without one in that of the browser. With a task the
// person changes something there, and does not sign in again if that was a moment ago. With again the engine asks for
// everything, as if it had never seen the person.
func (s *Service) BeginSignIn(ctx context.Context, language string, task Task, again bool) (string, Attempt, error) {
	action, known := actions[task]
	if task != "" && !known {
		return "", Attempt{}, fmt.Errorf("the sign-in engine has no task %.100q", task)
	}
	if err := s.client.send(ctx, http.MethodGet, protocolPath+"/certs", "", "", nil, nil); err != nil {
		return "", Attempt{}, err
	}
	attempt := Attempt{State: random(), Nonce: random(), Verifier: random(), Task: task, Again: again}
	challenge := sha256.Sum256([]byte(attempt.Verifier))
	query := url.Values{
		"client_id": {portalClient}, "response_type": {"code"}, "scope": {"openid"},
		"redirect_uri": {s.portal + callbackPath}, "state": {attempt.State}, "nonce": {attempt.Nonce},
		"code_challenge": {encode(challenge[:])}, "code_challenge_method": {"S256"},
	}
	if language != "" {
		query.Set("ui_locales", language)
	}
	if known {
		query.Set("kc_action", action)
	}
	if again {
		query.Set("prompt", "login")
	}
	return s.portal + protocolPath + "/auth?" + query.Encode(), attempt, nil
}

func same(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// FinishSignIn turns the answer of the engine into a person.
func (s *Service) FinishSignIn(ctx context.Context, answer Answer, attempt Attempt) (SignedIn, error) {
	if !same(attempt.State, answer.State) {
		return SignedIn{}, ErrStaleAnswer
	}
	// It keeps answers of other engines out: RFC 9207. It also differs if the engine has another public address than the
	// portal, so the reason must be in the log.
	if answer.Issuer != s.issuer {
		return SignedIn{}, fmt.Errorf("the sign-in engine calls itself %.100q, expected %q", answer.Issuer, s.issuer)
	}
	if answer.Error == "temporarily_unavailable" {
		// The sign-in page was open for too long.
		return SignedIn{}, ErrStaleAnswer
	}
	if answer.Error != "" {
		return SignedIn{}, fmt.Errorf("the sign-in engine answers %.100q", answer.Error)
	}
	var tokens struct {
		ID      string `json:"id_token"`
		Refresh string `json:"refresh_token"`
	}
	err := s.asPortal(ctx, "/token", url.Values{
		"grant_type": {"authorization_code"}, "code": {answer.Code}, "code_verifier": {attempt.Verifier},
		"redirect_uri": {s.portal + callbackPath},
	}, &tokens)
	if errors.Is(err, ErrSessionOver) {
		// The code was used already, or is too old.
		return SignedIn{}, ErrStaleAnswer
	}
	if err != nil {
		return SignedIn{}, err
	}
	token, err := s.verifier.Verify(ctx, tokens.ID)
	if err != nil {
		return SignedIn{}, fmt.Errorf("check the token of the sign-in engine: %w", err)
	}
	if !same(attempt.Nonce, token.Nonce) {
		return SignedIn{}, errors.New("the token of the sign-in engine belongs to another sign-in")
	}
	var claims struct {
		Username  string `json:"preferred_username"`
		Name      string `json:"name"`
		Given     string `json:"given_name"`
		Family    string `json:"family_name"`
		Email     string `json:"email"`
		SessionID string `json:"sid"`
		At        int64  `json:"auth_time"`
	}
	if err := token.Claims(&claims); err != nil {
		return SignedIn{}, fmt.Errorf("read the token of the sign-in engine: %w", err)
	}
	if token.Subject == "" || claims.Username == "" || claims.SessionID == "" || claims.At == 0 || tokens.Refresh == "" {
		return SignedIn{}, errors.New("the answer of the sign-in engine is not complete")
	}
	return SignedIn{
		UserID: token.Subject, Username: claims.Username, Email: claims.Email, DisplayName: strings.TrimSpace(claims.Name),
		GivenName: strings.TrimSpace(claims.Given), FamilyName: strings.TrimSpace(claims.Family),
		SessionID: claims.SessionID, RefreshToken: config.NewSecret(tokens.Refresh), At: time.Unix(claims.At, 0),
		Outcome: outcomeOf(attempt.Task, answer.TaskStatus),
	}, nil
}

// RenewSession tells the engine that a session is in use, and returns the next refresh token. If the session has ended
// there, the error is ErrSessionOver. Every other error says nothing about the session.
func (s *Service) RenewSession(ctx context.Context, refreshToken string) (string, error) {
	var tokens struct {
		Refresh string `json:"refresh_token"`
	}
	err := s.asPortal(ctx, "/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}}, &tokens)
	if err != nil {
		return "", err
	}
	if tokens.Refresh == "" {
		return "", errors.New("the sign-in engine gave no refresh token")
	}
	return tokens.Refresh, nil
}

// EndSession ends the session in the engine, and with it those of all applications. It can be repeated.
func (s *Service) EndSession(ctx context.Context, refreshToken string) error {
	err := s.asPortal(ctx, "/logout", url.Values{"refresh_token": {refreshToken}}, nil)
	if errors.Is(err, ErrSessionOver) {
		return nil
	}
	return err
}

// EndedSession checks the message with which the engine says that a session has ended, and returns the ID of the session.
func (s *Service) EndedSession(ctx context.Context, message string) (string, error) {
	token, err := s.verifier.VerifyLogout(ctx, message)
	if err != nil {
		return "", fmt.Errorf("check the message of the sign-in engine: %w", err)
	}
	if token.SessionID == "" {
		return "", errors.New("the message of the sign-in engine names no session")
	}
	return token.SessionID, nil
}

// asPortal sends a form with the signature of the application where people sign in.
func (s *Service) asPortal(ctx context.Context, path string, form url.Values, out any) error {
	assertion, err := s.portalKey.assertion(portalClient, s.issuer, s.now())
	if err != nil {
		return err
	}
	form.Set("client_id", portalClient)
	form.Set("client_assertion_type", assertionType)
	form.Set("client_assertion", assertion)
	err = s.client.send(ctx, http.MethodPost, protocolPath+path, "application/x-www-form-urlencoded", "", strings.NewReader(form.Encode()), out)
	if e, ok := errors.AsType[*statusError](err); ok && e.status == http.StatusBadRequest && e.reason == "invalid_grant" {
		return fmt.Errorf("%w: %w", ErrSessionOver, err)
	}
	return err
}
