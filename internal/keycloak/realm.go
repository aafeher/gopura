package keycloak

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/aafeher/gopura/internal/config"
)

const (
	realm = "gopura"
	// setupClient is the temporary access with all rights. The engine creates it at its very first start.
	setupClient = "gopura-setup"
	// serviceClient is the account of the portal. It can do nothing outside of the realm.
	serviceClient = "gopura-service"
	// portalClient is the portal as an application where people sign in. It has no rights.
	portalClient = "gopura-portal"
	// callbackPath is the only address to which the engine sends people back.
	callbackPath = "/api/v1/sign-in/callback"
	// endedPath is where the engine says that a session has ended.
	endedPath = "/api/v1/sign-in/ended"
	// assertionType says that an account proves itself with a signature.
	assertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	// adminScope makes the engine accept a token for changes. A role alone is not enough.
	adminScope = "kc-admin-api"
)

// The smallest set of rights that works.
var serviceRoles = []string{"manage-clients", "manage-realm", "manage-users"}

// Applications of the engine that nobody needs in our realm. The proxy does not let them through either.
var unusedClients = []string{"account-console", "admin-cli", "security-admin-console"}

// realmSettings says how the realm must be. What is not listed stays as the engine has it.
func realmSettings(mail config.Mail, language string) object {
	languages := []any{}
	for _, supported := range config.Languages {
		languages = append(languages, supported)
	}
	return object{ //nolint:gosec // The policy for passwords, not a password.
		"enabled":     true,
		"displayName": "Gopura",
		// Otherwise it would win over displayName.
		"displayNameHtml": "",
		// Requests of the services on the same server need no TLS, all others do.
		"sslRequired": "external",

		"registrationAllowed":    false,
		"rememberMe":             false,
		"editUsernameAllowed":    false,
		"loginWithEmailAllowed":  true,
		"duplicateEmailsAllowed": false,

		// Our own look, from keycloak/theme, in the languages of the interface.
		"loginTheme":                  "gopura",
		"emailTheme":                  "gopura",
		"internationalizationEnabled": true,
		"supportedLocales":            languages,
		"defaultLocale":               language,

		"passwordPolicy":      "length(12) and maxLength(128) and notUsername and notEmail",
		"bruteForceProtected": true,
		// After 10 mistakes each further one makes the pause a minute longer, up to 15. Nobody is locked out for good:
		// that would let anybody lock anybody out.
		"bruteForceStrategy":    "LINEAR",
		"waitIncrementSeconds":  60,
		"maxFailureWaitSeconds": 900,
		"permanentLockout":      false,
		"failureFactor":         10,

		"ssoSessionIdleTimeout": int(SessionIdle.Seconds()),
		"ssoSessionMaxLifespan": int(SessionLifetime.Seconds()),
		// Two requests can renew a session at the same moment. The tokens never leave the server.
		"revokeRefreshToken":  false,
		"accessTokenLifespan": int((5 * time.Minute).Seconds()),

		"defaultSignatureAlgorithm": "ES256",

		// The browser shows this name when it asks for a passkey.
		"webAuthnPolicyRpEntityName":             "Gopura",
		"webAuthnPolicyPasswordlessRpEntityName": "Gopura",
		// A passkey replaces the password and the code. So the device must know the person and check who holds it.
		"webAuthnPolicyPasswordlessPasskeysEnabled":             true,
		"webAuthnPolicyPasswordlessResidentKey":                 "required",
		"webAuthnPolicyPasswordlessUserVerificationRequirement": "required",

		// The one that correctSecondFactor corrects, not a copy.
		"browserFlow":     "browser",
		"directGrantFlow": "direct grant",

		// The one that correctReset corrects, not a copy.
		"resetCredentialsFlow": "reset credentials",
		// A mail can take longer than the 5 minutes of the engine.
		// How long a page that sets up an account can stay open without use: see docs/security.md, "An invitation".
		"accessCodeLifespanUserAction":       int((5 * time.Minute).Seconds()),
		"actionTokenGeneratedByUserLifespan": int((15 * time.Minute).Seconds()),

		"smtpServer": mailServer(mail),
		// Without a mail server the link would lead nowhere.
		"resetPasswordAllowed": mail.Host != "",
	}
}

// mailServer describes the mail server as the engine wants it: every value is a text.
func mailServer(mail config.Mail) object {
	if mail.Host == "" {
		return object{}
	}
	server := object{
		"host":            mail.Host,
		"port":            strconv.Itoa(mail.Port),
		"from":            mail.From,
		"fromDisplayName": "Gopura",
	}
	switch mail.Encryption {
	case config.MailStartTLS:
		server["starttls"] = "true"
	case config.MailTLS:
		server["ssl"] = "true"
	}
	if mail.User != "" {
		server["auth"] = "true"
		server["user"] = mail.User
		// Not the password: the engine reads it from the file gopura_mail whenever it sends.
		server["password"] = "${vault.mail}"
	}
	return server
}

const keyProvider = "org.keycloak.keys.KeyProvider"

// signingKeys are the keys of the realm, by the kind of their provider.
var signingKeys = []struct {
	provider string
	config   object
}{
	{"ecdsa-generated", object{"ecdsaEllipticCurveKey": []any{"P-256"}, "active": []any{"true"}, "enabled": []any{"true"}, "priority": []any{"100"}}},
	{"rsa-generated", object{"keySize": []any{"3072"}, "active": []any{"true"}, "enabled": []any{"true"}, "priority": []any{"100"}}},
}

// Service sets up and uses the sign-in engine.
type Service struct {
	client *client
	portal string
	// issuer is the name of the realm in tokens.
	issuer      string
	notify      string
	verifier    *oidc.IDTokenVerifier
	mail        config.Mail
	language    string
	signer      *signer
	portalKey   *signer
	setupSecret config.Secret
	logger      *slog.Logger
	now         func() time.Time
}

// New prepares the connection. It does not contact the engine yet. The address of the portal is the one for browsers, and
// the language the one for people who ask for none that exists.
func New(cfg config.Keycloak, portal string, mail config.Mail, language string, logger *slog.Logger) (*Service, error) {
	signer, err := newSigner(cfg.Key.Reveal(), servicePurpose)
	if err != nil {
		return nil, err
	}
	portalKey, err := newSigner(cfg.Key.Reveal(), portalPurpose)
	if err != nil {
		return nil, err
	}
	c, issuer := newClient(cfg.URL), portal+realmPath
	return &Service{
		client: c, portal: portal, issuer: issuer, notify: cfg.NotifyURL, verifier: newVerifier(c, issuer, time.Now),
		mail: mail, language: language, signer: signer, portalKey: portalKey, setupSecret: cfg.SetupSecret, logger: logger, now: time.Now,
	}, nil
}

// EnsureRealm makes the realm as it must be. It can be repeated: it changes only what is different, and says so in the log.
func (s *Service) EnsureRealm(ctx context.Context) error {
	setup, err := s.signInForSetup(ctx)
	switch {
	case err == nil:
		// It exists before the first start is complete, or because somebody repairs a lost key.
		if err := s.setUp(ctx, setup); err != nil {
			return fmt.Errorf("set up the sign-in engine: %w", err)
		}
	case !refused(err):
		return err
	}
	own, err := s.signIn(ctx)
	if err != nil {
		return explained(err)
	}
	return s.correct(ctx, own)
}

// Check finds out whether people can sign in: the engine answers, it has the address of the portal, and it accepts the portal.
func (s *Service) Check(ctx context.Context) error {
	issuer, err := s.client.issuer(ctx, realm)
	if err != nil {
		return explained(err)
	}
	if issuer != s.issuer {
		return fmt.Errorf("the sign-in engine has the address %s, and the portal expects %s", issuer, s.issuer)
	}
	return explained(s.tryAccount(ctx))
}

// PublicPath is a path of the engine that the proxy lets every visitor reach.
const PublicPath = realmPath + "/.well-known/openid-configuration"

// explained says where to read on if the engine refuses the portal.
func explained(err error) error {
	if refused(err) {
		return fmt.Errorf("the sign-in engine refuses the portal, see \"The portal is refused\" in docs/operations.md: %w", err)
	}
	return err
}

// refused says that the engine works, but does not accept the account or the realm.
func refused(err error) bool {
	return isStatus(err, http.StatusUnauthorized) || isStatus(err, http.StatusForbidden) || isStatus(err, http.StatusBadRequest) || isStatus(err, http.StatusNotFound)
}

func (s *Service) signInForSetup(ctx context.Context) (*session, error) {
	token, err := s.client.token(ctx, "master", url.Values{
		"grant_type": {"client_credentials"}, "client_id": {setupClient}, "client_secret": {s.setupSecret.Reveal()},
	})
	return &session{client: s.client, token: token}, err
}

// signIn signs in as the portal.
func (s *Service) signIn(ctx context.Context) (*session, error) {
	audience, err := s.client.issuer(ctx, realm)
	if err != nil {
		return nil, err
	}
	assertion, err := s.signer.assertion(serviceClient, audience, s.now())
	if err != nil {
		return nil, err
	}
	token, err := s.client.token(ctx, realm, url.Values{
		"grant_type":            {"client_credentials"},
		"client_id":             {serviceClient},
		"client_assertion_type": {assertionType},
		"client_assertion":      {assertion},
	})
	return &session{client: s.client, token: token}, err
}

// setUp creates the realm and the account of the portal. Only when that account works, it removes the temporary access.
func (s *Service) setUp(ctx context.Context, setup *session) error {
	err := setup.call(ctx, http.MethodGet, "/admin/realms/"+realm, nil, nil)
	if isStatus(err, http.StatusNotFound) {
		settings := realmSettings(s.mail, s.language)
		settings["realm"] = realm
		if err := setup.call(ctx, http.MethodPost, "/admin/realms", settings, nil); err != nil {
			return err
		}
		// The rights for the new realm are only in a new token.
		setup, err = s.signInForSetup(ctx)
	}
	if err != nil {
		return err
	}
	// Before the account, because nobody can sign in at a realm that is disabled.
	if err := s.correct(ctx, setup); err != nil {
		return err
	}
	// An account that works is kept: another portal may have just made it.
	if err := s.tryAccount(ctx); err != nil {
		if err := s.setUpAccount(ctx, setup); err != nil {
			return err
		}
		if err := s.tryAccount(ctx); err != nil {
			return err
		}
	}
	id, err := setup.clientID(ctx, "master", setupClient)
	if err != nil {
		return err
	}
	if err := setup.call(ctx, http.MethodDelete, "/admin/realms/master/clients/"+id, nil, nil); err != nil {
		return err
	}
	s.logger.Info("the portal has its own access to the sign-in engine, the temporary one is removed")
	return nil
}

// tryAccount finds out whether the account of the portal works and has rights.
func (s *Service) tryAccount(ctx context.Context) error {
	own, err := s.signIn(ctx)
	if err != nil {
		return err
	}
	return own.call(ctx, http.MethodGet, "/admin/realms/"+realm, nil, nil)
}

// setUpAccount makes the account of the portal anew, so that nothing is left of an earlier one.
func (s *Service) setUpAccount(ctx context.Context, setup *session) error {
	id, err := setup.clientID(ctx, realm, serviceClient)
	if err != nil {
		return err
	}
	if id != "" {
		if err := setup.call(ctx, http.MethodDelete, clients+"/"+id, nil, nil); err != nil {
			return err
		}
	}
	keys, err := s.signer.keys()
	if err != nil {
		return err
	}
	if err := setup.call(ctx, http.MethodPost, clients, object{
		"clientId":                  serviceClient,
		"name":                      "Gopura",
		"protocol":                  "openid-connect",
		"serviceAccountsEnabled":    true,
		"publicClient":              false,
		"standardFlowEnabled":       false,
		"implicitFlowEnabled":       false,
		"directAccessGrantsEnabled": false,
		"fullScopeAllowed":          false,
		"defaultClientScopes":       []string{adminScope},
		"optionalClientScopes":      []string{},
		"clientAuthenticatorType":   "client-jwt",
		"attributes": object{
			"use.jwks.string":                 "true",
			"jwks.string":                     keys,
			"token.endpoint.auth.signing.alg": "ES256",
		},
	}, nil); err != nil {
		return err
	}
	if id, err = setup.clientID(ctx, realm, serviceClient); err != nil {
		return err
	}
	management, err := setup.clientID(ctx, realm, "realm-management")
	if err != nil {
		return err
	}
	if id == "" || management == "" {
		return errors.New("a client is missing that was just there")
	}
	var roles []object
	if err := setup.call(ctx, http.MethodGet, clients+"/"+management+"/roles", nil, &roles); err != nil {
		return err
	}
	roles = slices.DeleteFunc(roles, func(role object) bool {
		name, _ := role["name"].(string)
		return !slices.Contains(serviceRoles, name)
	})
	if len(roles) != len(serviceRoles) {
		return fmt.Errorf("the sign-in engine has %d of the %d rights that the portal needs", len(roles), len(serviceRoles))
	}
	var user struct {
		ID string `json:"id"`
	}
	if err := setup.call(ctx, http.MethodGet, clients+"/"+id+"/service-account-user", nil, &user); err != nil {
		return err
	}
	// The account has the rights, and its tokens may carry them.
	for _, path := range []string{
		"/admin/realms/" + realm + "/users/" + user.ID + "/role-mappings/clients/" + management,
		clients + "/" + id + "/scope-mappings/clients/" + management,
	} {
		if err := setup.call(ctx, http.MethodPost, path, roles, nil); err != nil {
			return err
		}
	}
	return nil
}

// correct compares the realm with what it must be, and changes what is different.
func (s *Service) correct(ctx context.Context, own *session) error {
	// The keys first, because a setting refers to them.
	if err := s.correctKeys(ctx, own); err != nil {
		return err
	}
	// Before the settings, which can add a mail server. At the very first start nobody has an account yet.
	if err := s.correctReset(ctx, own); err != nil {
		return err
	}
	if err := s.correctSecondFactor(ctx, own); err != nil {
		return err
	}
	if err := s.correctProfile(ctx, own); err != nil {
		return err
	}
	var present object
	if err := own.call(ctx, http.MethodGet, "/admin/realms/"+realm, nil, &present); err != nil {
		return err
	}
	wanted := realmSettings(s.mail, s.language)
	if wrong := different(present, wanted); len(wrong) > 0 {
		if err := own.call(ctx, http.MethodPut, "/admin/realms/"+realm, wanted, nil); err != nil {
			return err
		}
		s.logger.Info("corrected the sign-in engine", "settings", wrong)
	}
	for _, name := range unusedClients {
		if err := s.disable(ctx, own, name); err != nil {
			return err
		}
	}
	return s.correctPortal(ctx, own)
}

func (s *Service) disable(ctx context.Context, own *session, name string) error {
	id, err := own.clientID(ctx, realm, name)
	if err != nil || id == "" {
		return err
	}
	path := clients + "/" + id
	var present object
	if err := own.call(ctx, http.MethodGet, path, nil, &present); err != nil {
		return err
	}
	if present["enabled"] == false {
		return nil
	}
	if err := own.call(ctx, http.MethodPut, path, object{"clientId": name, "enabled": false}, nil); err != nil {
		return err
	}
	s.logger.Info("disabled an application of the sign-in engine", "client", name)
	return nil
}

// signInScopes is what the portal and every application learn about a person: the ID and the time of the sign-in, the
// names, the address. No other scope may be asked for: "offline_access" would give a token that outlives every session.
var signInScopes = []string{"basic", "profile", "email"}

// correctPortal makes the application where people sign in to the portal.
func (s *Service) correctPortal(ctx context.Context, own *session) error {
	keys, err := s.portalKey.keys()
	if err != nil {
		return err
	}
	wanted := object{
		"clientId":                  portalClient,
		"name":                      "Gopura",
		"protocol":                  "openid-connect",
		"enabled":                   true,
		"publicClient":              false,
		"bearerOnly":                false,
		"standardFlowEnabled":       true,
		"implicitFlowEnabled":       false,
		"directAccessGrantsEnabled": false,
		"serviceAccountsEnabled":    false,
		"consentRequired":           false,
		"frontchannelLogout":        false,
		"fullScopeAllowed":          false,
		// Where the last page of an invitation leads.
		"baseUrl":                 s.portal + "/",
		"redirectUris":            []any{s.portal + callbackPath},
		"webOrigins":              []any{},
		"clientAuthenticatorType": "client-jwt",
	}
	ended := ""
	if s.notify != "" {
		ended = s.notify + endedPath
	}
	attributes := object{
		"backchannel.logout.url":              ended,
		"backchannel.logout.session.required": "true",
		"use.jwks.string":                     "true",
		"jwks.string":                         keys,
		"use.jwks.url":                        "false",
		"token.endpoint.auth.signing.alg":     "ES256",
		// Without PKCE the engine refuses.
		"pkce.code.challenge.method": "S256",
		// The other ways to a token.
		"oauth2.device.authorization.grant.enabled": "false",
		"oidc.ciba.grant.enabled":                   "false",
		"standard.token.exchange.enabled":           "false",
	}
	id, err := own.clientID(ctx, realm, portalClient)
	if err != nil {
		return err
	}
	if id == "" {
		wanted["attributes"] = attributes
		// Only a new application takes them from here.
		wanted["defaultClientScopes"] = signInScopes
		wanted["optionalClientScopes"] = []string{}
		if err := own.call(ctx, http.MethodPost, clients, wanted, nil); err != nil {
			return err
		}
		s.logger.Info("added the portal to the sign-in engine")
		return nil
	}
	var present object
	if err := own.call(ctx, http.MethodGet, clients+"/"+id, nil, &present); err != nil {
		return err
	}
	return s.correctClient(ctx, own, present, wanted, attributes, signInScopes)
}

// correctClient compares an application with what it must be, and changes what is different.
func (s *Service) correctClient(ctx context.Context, own *session, present, wanted, attributes object, scopes []string) error {
	name, path := wanted["clientId"], fmt.Sprintf("%s/%s", clients, present["id"])
	if redirects, ok := present["redirectUris"].([]any); ok {
		// The engine keeps no order.
		slices.SortFunc(redirects, func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
	}
	have, _ := present["attributes"].(object)
	wrong := append(different(present, wanted), different(have, attributes)...)
	// Another sequence of steps for this application would go around the one of the realm. An empty text removes it.
	if flows, _ := present["authenticationFlowBindingOverrides"].(object); len(flows) > 0 {
		for name := range flows {
			flows[name] = ""
		}
		wanted["authenticationFlowBindingOverrides"] = flows
		wrong = append(wrong, "authenticationFlowBindingOverrides")
	}
	if err := s.correctScopes(ctx, own, path, name, scopes); err != nil {
		return err
	}
	if len(wrong) == 0 {
		return nil
	}
	wanted["attributes"] = attributes
	if err := own.call(ctx, http.MethodPut, path, wanted, nil); err != nil {
		return err
	}
	s.logger.Info("corrected an application in the sign-in engine", "client", name, "settings", wrong)
	return nil
}

// correctScopes leaves an application exactly these scopes.
func (s *Service) correctScopes(ctx context.Context, own *session, client string, name any, scopes []string) error {
	missing := slices.Clone(scopes)
	for _, kind := range []string{"default-client-scopes", "optional-client-scopes"} {
		var present []object
		if err := own.call(ctx, http.MethodGet, client+"/"+kind, nil, &present); err != nil {
			return err
		}
		for _, scope := range present {
			scopeName, _ := scope["name"].(string)
			if kind == "default-client-scopes" && slices.Contains(missing, scopeName) {
				missing = slices.DeleteFunc(missing, func(other string) bool { return other == scopeName })
				continue
			}
			if err := own.call(ctx, http.MethodDelete, fmt.Sprintf("%s/%s/%s", client, kind, scope["id"]), nil, nil); err != nil {
				return err
			}
			s.logger.Info("removed a scope of an application in the sign-in engine", "client", name, "scope", scopeName)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	var all []object
	if err := own.call(ctx, http.MethodGet, "/admin/realms/"+realm+"/client-scopes", nil, &all); err != nil {
		return err
	}
	for _, scopeName := range missing {
		i := slices.IndexFunc(all, func(scope object) bool { return scope["name"] == scopeName })
		if i < 0 {
			return fmt.Errorf("the sign-in engine has no scope %q", scopeName)
		}
		if err := own.call(ctx, http.MethodPut, fmt.Sprintf("%s/default-client-scopes/%s", client, all[i]["id"]), nil, nil); err != nil {
			return err
		}
		s.logger.Info("added a scope of an application in the sign-in engine", "client", name, "scope", scopeName)
	}
	return nil
}

const authentication = "/admin/realms/" + realm + "/authentication"

// correctReset makes a forgotten password replace only the password. As the engine is delivered, whoever can read the
// mailbox also sets up a new second factor and is signed in at once.
func (s *Service) correctReset(ctx context.Context, own *session) error {
	const flow = authentication + "/flows/reset%20credentials/executions"
	var steps []object
	if err := own.call(ctx, http.MethodGet, flow, nil, &steps); err != nil {
		return err
	}
	mailed, replaced := false, false
	for i, step := range steps {
		var changed bool
		var err error
		switch step["providerId"] {
		case "reset-otp":
			replaced = true
			// The group around it, not only the step: the engine refuses everybody in a group where nothing is left to do.
			if group := groupOf(steps, i); group >= 0 {
				step = steps[group]
			}
			changed, err = requireStep(ctx, own, flow, step, "DISABLED")
		case "reset-credential-email":
			mailed = true
			// Afterwards the person signs in as always, with the second factor.
			changed, err = configureStep(ctx, own, step, "gopura-reset", object{"force-login": "true"})
		}
		if err != nil {
			return err
		}
		if changed {
			s.logger.Info("corrected what a forgotten password can replace", "step", step["displayName"])
		}
	}
	if !mailed || !replaced {
		return errors.New("the sign-in engine resets passwords in an unknown way")
	}
	return nil
}

// passkeyIsEnough is the condition of the second factor: it is skipped only after a sign-in with a passkey.
var passkeyIsEnough = object{"credentials": "webauthn-passwordless"} //nolint:gosec // The name of a kind, not a secret.

// secondFactor says for each flow what the group of the second factor must be, and each step in it, by its provider.
var secondFactor = []struct {
	flow, code, group string
	steps             map[string]string
}{
	{"browser", "auth-otp-form", "CONDITIONAL", map[string]string{
		// The engine skips a group whose conditions are all disabled, so this one has to stay.
		"conditional-credential": "REQUIRED",
		// Whoever has no authenticator app has to set one up.
		"auth-otp-form": "REQUIRED",
		// As delivered, only those are asked who have a second factor already.
		"conditional-user-configured":   "DISABLED",
		"webauthn-authenticator":        "DISABLED",
		"auth-recovery-authn-code-form": "DISABLED",
	}},
	// An application that sends the password itself. Nothing can be set up there, so whoever has no app is refused.
	{"direct%20grant", "direct-grant-validate-otp", "REQUIRED", map[string]string{
		"direct-grant-validate-otp":   "REQUIRED",
		"conditional-user-configured": "DISABLED",
	}},
}

// recently is how old the last sign-in may be when somebody changes the password or adds a second factor. Otherwise a
// computer that was left alone would be enough.
var recently = object{"max_auth_age": strconv.Itoa(int((5 * time.Minute).Seconds()))}

// ownTasks are the tasks of the engine that people can open for themselves. The address of the sign-in names one, and
// everybody can write such an address.
var ownTasks = []struct {
	alias    string
	settings object
}{
	// Before every other task: whoever knows only the password must not choose a new password, for example.
	{"CONFIGURE_TOTP", object{"enabled": true, "priority": 1, "config": recently}},
	{"UPDATE_PASSWORD", object{"enabled": true, "config": recently}},
	{"webauthn-register-passwordless", object{"enabled": true, "config": recently}},
	// With a passkey alone left, the password would be enough to set up a new authenticator app.
	{"delete_credential", object{"enabled": false}},
	// The sign-in accepts neither of them.
	{"webauthn-register", object{"enabled": false}},
	{"CONFIGURE_RECOVERY_AUTHN_CODES", object{"enabled": false}},
	// Names and addresses come from the portal.
	{"UPDATE_PROFILE", object{"enabled": false}},
}

// profile is what the engine knows about a person, and applications receive.
var profile = []string{"username", "email", "firstName", "lastName"}

// correctProfile lets nobody change the own name or address in the engine, on whatever page. An application could take
// somebody with the address of another person for that person.
func (s *Service) correctProfile(ctx context.Context, own *session) error {
	const path = "/admin/realms/" + realm + "/users/profile"
	var settings object
	if err := own.call(ctx, http.MethodGet, path, nil, &settings); err != nil {
		return err
	}
	attributes, _ := settings["attributes"].([]any)
	found, changed := 0, false
	for _, entry := range attributes {
		attribute, _ := entry.(object)
		name, _ := attribute["name"].(string)
		if !slices.Contains(profile, name) {
			continue
		}
		found++
		permissions, _ := attribute["permissions"].(object)
		if permissions == nil {
			permissions = object{"view": []any{"admin", "user"}}
		}
		if reflect.DeepEqual(permissions["edit"], []any{"admin"}) {
			continue
		}
		permissions["edit"] = []any{"admin"}
		attribute["permissions"] = permissions
		changed = true
	}
	if found != len(profile) {
		return fmt.Errorf("the sign-in engine has %d of the %d fields of a person", found, len(profile))
	}
	if !changed {
		return nil
	}
	if err := own.call(ctx, http.MethodPut, path, settings, nil); err != nil {
		return err
	}
	s.logger.Info("corrected who can change names and addresses in the sign-in engine")
	return nil
}

// correctSecondFactor makes everybody use a passkey, or a password and a code.
func (s *Service) correctSecondFactor(ctx context.Context, own *session) error {
	for _, wanted := range secondFactor {
		if err := s.correctFactorSteps(ctx, own, authentication+"/flows/"+wanted.flow+"/executions", wanted.code, wanted.group, wanted.steps); err != nil {
			return err
		}
	}
	for _, wanted := range ownTasks {
		path := authentication + "/required-actions/" + wanted.alias
		var action object
		if err := own.call(ctx, http.MethodGet, path, nil, &action); err != nil {
			return err
		}
		if len(different(action, wanted.settings)) == 0 {
			continue
		}
		maps.Copy(action, wanted.settings)
		if err := own.call(ctx, http.MethodPut, path, action, nil); err != nil {
			return err
		}
		s.logger.Info("corrected a task for the password, the second factor or the profile", "task", wanted.alias)
	}
	return nil
}

func (s *Service) correctFactorSteps(ctx context.Context, own *session, flow, code, around string, wanted map[string]string) error {
	var steps []object
	if err := own.call(ctx, http.MethodGet, flow, nil, &steps); err != nil {
		return err
	}
	group := groupOf(steps, slices.IndexFunc(steps, func(step object) bool { return step["providerId"] == code }))
	if group < 0 {
		return errors.New("the sign-in engine asks for the second factor in an unknown way")
	}
	inside := steps[group+1:]
	if end := slices.IndexFunc(inside, func(step object) bool { return level(step) <= level(steps[group]) }); end >= 0 {
		inside = inside[:end]
	}
	found := map[string]bool{}
	for _, step := range inside {
		provider, _ := step["providerId"].(string)
		if wanted[provider] == "" || found[provider] {
			return fmt.Errorf("the sign-in engine has an unknown step for the second factor: %q", step["displayName"])
		}
		found[provider] = true
	}
	if len(found) != len(wanted) {
		return fmt.Errorf("the sign-in engine has %d of the %d steps for the second factor", len(found), len(wanted))
	}

	correct := func(step object, change func() (bool, error)) error {
		changed, err := change()
		if changed && err == nil {
			s.logger.Info("corrected when a second factor is needed", "step", step["displayName"])
		}
		return err
	}
	require := func(step object, requirement string) error {
		return correct(step, func() (bool, error) { return requireStep(ctx, own, flow, step, requirement) })
	}
	for _, step := range inside {
		if step["providerId"] == "conditional-credential" {
			if err := correct(step, func() (bool, error) {
				return configureStep(ctx, own, step, "gopura-second-factor", passkeyIsEnough)
			}); err != nil {
				return err
			}
		}
	}
	// What is switched off comes last. Otherwise the group could be without any condition for a moment, and be skipped.
	for _, requirement := range []string{"REQUIRED", "DISABLED"} {
		for _, step := range inside {
			if provider, _ := step["providerId"].(string); wanted[provider] != requirement {
				continue
			}
			if err := require(step, requirement); err != nil {
				return err
			}
		}
		if err := require(steps[group], around); err != nil {
			return err
		}
	}
	return nil
}

// requireStep sets whether a step of a flow is needed, and says whether that was a change.
func requireStep(ctx context.Context, own *session, flow string, step object, requirement string) (bool, error) {
	if step["requirement"] == requirement {
		return false, nil
	}
	step["requirement"] = requirement
	return true, own.call(ctx, http.MethodPut, flow, step, nil)
}

// configureStep gives a step of a flow exactly these settings, and says whether that was a change.
func configureStep(ctx context.Context, own *session, step object, alias string, wanted object) (bool, error) {
	id, _ := step["authenticationConfig"].(string)
	if id == "" {
		return true, own.call(ctx, http.MethodPost, fmt.Sprintf("%s/executions/%s/config", authentication, step["id"]),
			object{"alias": alias, "config": wanted}, nil)
	}
	var present object
	if err := own.call(ctx, http.MethodGet, authentication+"/config/"+id, nil, &present); err != nil {
		return false, err
	}
	config, _ := present["config"].(object)
	if len(config) == len(wanted) && len(different(config, wanted)) == 0 {
		return false, nil
	}
	present["config"] = wanted
	return true, own.call(ctx, http.MethodPut, authentication+"/config/"+id, present, nil)
}

// groupOf returns the index of the group around a step, or -1.
func groupOf(steps []object, i int) int {
	for group := i - 1; group >= 0; group-- {
		if level(steps[group]) < level(steps[i]) {
			return group
		}
	}
	return -1
}

// level says how deep a step is inside of groups.
func level(step object) float64 {
	depth, _ := step["level"].(float64)
	return depth
}

func (s *Service) correctKeys(ctx context.Context, own *session) error {
	path := "/admin/realms/" + realm + "/components"
	var components []object
	if err := own.call(ctx, http.MethodGet, path+"?type="+keyProvider, nil, &components); err != nil {
		return err
	}
	for _, key := range signingKeys {
		found := false
		for _, component := range components {
			if component["providerId"] != key.provider {
				continue
			}
			found = true
			present, _ := component["config"].(object)
			if len(different(present, key.config)) == 0 {
				continue
			}
			component["config"] = key.config
			if err := own.call(ctx, http.MethodPut, fmt.Sprintf("%s/%s", path, component["id"]), component, nil); err != nil {
				return err
			}
			s.logger.Info("corrected a key of the sign-in engine", "key", component["name"])
		}
		if found {
			continue
		}
		if err := own.call(ctx, http.MethodPost, path, object{
			"name": key.provider, "providerId": key.provider, "providerType": keyProvider, "config": key.config,
		}, nil); err != nil {
			return err
		}
		s.logger.Info("added a key of the sign-in engine", "key", key.provider)
	}
	return nil
}

// different returns the names of the settings that are not as wanted, in order. An empty text and a missing one are the
// same.
func different(present, wanted object) []string {
	var names []string
	for name, want := range wanted {
		have := present[name]
		if number, ok := want.(int); ok {
			// Numbers in JSON arrive as float64.
			want = float64(number)
		}
		if have == nil && want == "" {
			continue
		}
		if !reflect.DeepEqual(have, want) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
