package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/config"
)

var noMail = config.Mail{}

const testPortal = "https://gopura.test"

func ensure(t *testing.T, cfg config.Keycloak) (string, error) {
	t.Helper()
	return ensureWithMail(t, cfg, noMail)
}

func ensureWithMail(t *testing.T, cfg config.Keycloak, mail config.Mail) (string, error) {
	t.Helper()
	var log bytes.Buffer
	s, err := New(cfg, testPortal, mail, "hu", slog.New(slog.NewTextHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	err = s.EnsureRealm(t.Context())
	return log.String(), err
}

func mustEnsure(t *testing.T, cfg config.Keycloak) string {
	t.Helper()
	log, err := ensure(t, cfg)
	if err != nil {
		t.Fatalf("EnsureRealm() = %v, log: %s", err, log)
	}
	return log
}

// portal signs in as the account of the portal.
func portal(t *testing.T, cfg config.Keycloak) *session {
	t.Helper()
	s, err := New(cfg, testPortal, noMail, "hu", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	own, err := s.signIn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return own
}

func TestTheTemporaryAccessIsGoneAfterTheFirstStart(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	if id := clientID(t, administrator(t), "master", setupClient); id != "" {
		t.Error("the temporary access still exists")
	}
	if log := mustEnsure(t, cfg); strings.Contains(log, "level=") {
		t.Errorf("the second start logged %q, want no change", log)
	}
}

func TestTheTemporaryAccessStaysUntilThePortalHasItsOwn(t *testing.T) {
	cfg := fresh(t)
	a := administrator(t)
	// Without this scope the engine refuses the account of the portal, so the last check of the setup must fail.
	do(t, a, http.MethodPost, "/admin/realms", object{"realm": "gopura", "enabled": true}, nil)
	a = administrator(t)
	var scopes []object
	do(t, a, http.MethodGet, "/admin/realms/gopura/client-scopes", nil, &scopes)
	for _, scope := range scopes {
		if scope["name"] == adminScope {
			do(t, a, http.MethodDelete, "/admin/realms/gopura/client-scopes/"+scope["id"].(string), nil, nil)
		}
	}
	if _, err := ensure(t, cfg); err == nil {
		t.Fatal("EnsureRealm() = nil, want an error")
	}
	if clientID(t, administrator(t), "master", setupClient) == "" {
		t.Error("the temporary access is gone, and nobody could repair the realm")
	}
}

func TestThePortalMayDoOnlyWhatItNeeds(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	own := portal(t, cfg)
	for _, path := range []string{"", "/users", "/clients", "/groups"} {
		do(t, own, http.MethodGet, "/admin/realms/gopura"+path, nil, nil)
	}
	for _, refused := range []struct {
		method, path string
		in           any
	}{
		{http.MethodGet, "/admin/realms/master", nil},
		{http.MethodGet, "/admin/realms/master/users", nil},
		{http.MethodPost, "/admin/realms", object{"realm": "other"}},
	} {
		if err := own.call(t.Context(), refused.method, refused.path, refused.in, nil); !isStatus(err, http.StatusForbidden) {
			t.Errorf("%s %s = %v, want 403", refused.method, refused.path, err)
		}
	}

	a := administrator(t)
	id := clientID(t, a, "gopura", serviceClient)
	management := clientID(t, a, "gopura", "realm-management")
	var user, all object
	var roles []object
	do(t, a, http.MethodGet, "/admin/realms/gopura/clients/"+id+"/service-account-user", nil, &user)
	do(t, a, http.MethodGet, "/admin/realms/gopura/clients/"+management+"/roles/realm-admin", nil, &all)
	mappings := "/admin/realms/gopura/users/" + user["id"].(string) + "/role-mappings/clients/" + management
	if err := own.call(t.Context(), http.MethodPost, mappings, []object{all}, nil); !isStatus(err, http.StatusForbidden) {
		t.Errorf("the portal gave itself all rights: %v, want 403", err)
	}
	do(t, a, http.MethodGet, mappings, nil, &roles)
	var names []string
	for _, role := range roles {
		names = append(names, role["name"].(string))
	}
	slices.Sort(names)
	if want := []string{"manage-clients", "manage-realm", "manage-users"}; !slices.Equal(names, want) {
		t.Errorf("roles = %v, want %v", names, want)
	}
}

func TestTheEngineIsChecked(t *testing.T) {
	cfg := fresh(t)
	check := func(cfg config.Keycloak, portal string) error {
		t.Helper()
		s, err := New(cfg, portal, noMail, "hu", slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		return s.Check(t.Context())
	}
	if check(cfg, testPortal) == nil {
		t.Error("an engine that is not set up yet passes")
	}
	mustEnsure(t, cfg)
	if err := check(cfg, testPortal); err != nil {
		t.Errorf("an engine that works: %v", err)
	}
	if err := check(cfg, "https://other.test"); err == nil || !strings.Contains(err.Error(), "https://other.test") {
		t.Errorf("another address = %v, want it to be named", err)
	}
	if err := check(settings(t, strings.Repeat("b", 64)), testPortal); err == nil || !strings.Contains(err.Error(), "docs/operations.md") {
		t.Errorf("another key = %v, want it to say where to read on", err)
	}
}

func TestAnotherKeyIsRefused(t *testing.T) {
	mustEnsure(t, fresh(t))
	log, err := ensure(t, settings(t, strings.Repeat("b", 64)))
	if err == nil {
		t.Fatal("EnsureRealm() = nil, want an error")
	}
	if !strings.Contains(err.Error(), "docs/operations.md") {
		t.Errorf("error = %v, want it to say where to read on", err)
	}
	if strings.Contains(log+err.Error(), testSetupSecret) || strings.Contains(log+err.Error(), "bbbb") {
		t.Errorf("a secret is in the log or in the error: %s %v", log, err)
	}
}

func TestNewTemporaryAccessRepairsALostKey(t *testing.T) {
	mustEnsure(t, fresh(t))
	a := administrator(t)
	do(t, a, http.MethodPost, "/admin/realms/gopura/users", object{"username": "kept", "enabled": true}, nil)
	allowSetup(t, a)
	cfg := settings(t, strings.Repeat("c", 64))
	mustEnsure(t, cfg)
	var users []object
	do(t, portal(t, cfg), http.MethodGet, "/admin/realms/gopura/users?username=kept", nil, &users)
	if len(users) != 1 {
		t.Errorf("found %d people, want the one from before", len(users))
	}
	if _, err := ensure(t, settings(t, strings.Repeat("a", 64))); err == nil {
		t.Error("the old key still works")
	}
}

func TestNewTemporaryAccessRepairsADisabledRealm(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	a := administrator(t)
	do(t, a, http.MethodPut, "/admin/realms/gopura", object{"enabled": false}, nil)
	if _, err := ensure(t, cfg); err == nil || !strings.Contains(err.Error(), "docs/operations.md") {
		t.Errorf("error = %v, want it to say where to read on", err)
	}
	allowSetup(t, a)
	mustEnsure(t, cfg)
	if clientID(t, a, "master", setupClient) != "" {
		t.Error("the temporary access still exists")
	}
}

// Otherwise a second portal that starts at the same time could lock both out.
func TestAnAccountThatWorksIsKept(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	a := administrator(t)
	before := clientID(t, a, "gopura", serviceClient)
	allowSetup(t, a)
	mustEnsure(t, cfg)
	if after := clientID(t, a, "gopura", serviceClient); after != before {
		t.Error("the account was made anew")
	}
	if clientID(t, a, "master", setupClient) != "" {
		t.Error("the temporary access still exists")
	}
}

func TestSettingsAreCorrectedAtTheNextStart(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	a := administrator(t)
	do(t, a, http.MethodPost, "/admin/realms/gopura/authentication/flows/reset%20credentials/copy", object{"newName": "copy"}, nil)
	do(t, a, http.MethodPut, "/admin/realms/gopura", object{
		"resetCredentialsFlow": "copy", "browserFlow": "copy", "directGrantFlow": "copy", "webAuthnPolicyPasswordlessRpEntityName": "Gopura",
		"webAuthnPolicyPasswordlessPasskeysEnabled": false, "webAuthnPolicyPasswordlessUserVerificationRequirement": "discouraged",
		"actionTokenGeneratedByUserLifespan": 999999, "bruteForceProtected": false, "waitIncrementSeconds": 0, "registrationAllowed": true, "ssoSessionMaxLifespan": 999999,
		"passwordPolicy": "length(1)", "displayNameHtml": "Keycloak", "defaultSignatureAlgorithm": "RS256",
		"loginTheme": "", "emailTheme": "", "resetPasswordAllowed": true, "supportedLocales": []any{"de"}, "defaultLocale": "de",
	}, nil)
	console := clientID(t, a, "gopura", "account-console")
	do(t, a, http.MethodPut, "/admin/realms/gopura/clients/"+console, object{"clientId": "account-console", "enabled": true}, nil)
	log := mustEnsure(t, cfg)
	for _, name := range []string{
		"bruteForceProtected", "waitIncrementSeconds", "registrationAllowed", "ssoSessionMaxLifespan", "passwordPolicy", "displayNameHtml",
		"browserFlow", "directGrantFlow", "webAuthnPolicyPasswordlessPasskeysEnabled", "webAuthnPolicyPasswordlessUserVerificationRequirement",
		"resetCredentialsFlow", "actionTokenGeneratedByUserLifespan", "defaultSignatureAlgorithm", "loginTheme", "emailTheme", "resetPasswordAllowed", "supportedLocales", "defaultLocale", "account-console",
	} {
		if !strings.Contains(log, name) {
			t.Errorf("log = %q, want it to name %s", log, name)
		}
	}
	var realm, client object
	do(t, a, http.MethodGet, "/admin/realms/gopura", nil, &realm)
	if wrong := different(realm, realmSettings(noMail, "hu")); len(wrong) != 0 {
		t.Errorf("still different: %v", wrong)
	}
	if realm["defaultLocale"] != "hu" {
		t.Errorf("default language = %v, want the one of the installation", realm["defaultLocale"])
	}
	do(t, a, http.MethodGet, "/admin/realms/gopura/clients/"+console, nil, &client)
	if client["enabled"] != false {
		t.Error("the account console is enabled again")
	}
}

func TestTokensAreSignedWithStrongKeys(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	// A second start must not add more keys.
	mustEnsure(t, cfg)
	var keys struct {
		Active map[string]string
		Keys   []struct {
			Algorithm, Status, Use, PublicKey, Kid string
		}
	}
	do(t, administrator(t), http.MethodGet, "/admin/realms/gopura/keys", nil, &keys)
	count := map[string]int{}
	for _, key := range keys.Keys {
		count[key.Algorithm]++
		// In Base64 a key of 3072 bits has more than 500 characters, one of 2048 less than 400.
		if key.Algorithm == "RS256" && len(key.PublicKey) < 500 {
			t.Errorf("the RSA key is shorter than 3072 bits: %d characters", len(key.PublicKey))
		}
	}
	if count["ES256"] != 1 || count["RS256"] != 1 {
		t.Errorf("keys = %v, want one for ES256 and one for RS256", count)
	}
}

func TestEveryKeyIsCorrected(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	a := administrator(t)
	const path = "/admin/realms/gopura/components"
	do(t, a, http.MethodPost, path, object{
		"name": "weak", "providerId": "rsa-generated", "providerType": keyProvider,
		"config": object{"keySize": []string{"2048"}, "priority": []string{"200"}},
	}, nil)
	var components []object
	do(t, a, http.MethodGet, path+"?type="+keyProvider, nil, &components)
	for _, component := range components {
		if component["providerId"] == "ecdsa-generated" {
			component["config"].(object)["active"] = []string{"false"}
			do(t, a, http.MethodPut, path+"/"+component["id"].(string), component, nil)
		}
	}
	mustEnsure(t, cfg)
	do(t, a, http.MethodGet, path+"?type="+keyProvider, nil, &components)
	checked := 0
	for _, component := range components {
		for _, key := range signingKeys {
			if component["providerId"] == key.provider {
				checked++
				if wrong := different(component["config"].(object), key.config); len(wrong) > 0 {
					t.Errorf("%s: still different: %v", component["name"], wrong)
				}
			}
		}
	}
	// The engine may have added one of its own while ours was not active.
	if checked < 3 {
		t.Errorf("found %d keys, want at least 3", checked)
	}
}

func TestAnEngineThatDoesNotAnswerIsAnError(t *testing.T) {
	cfg := config.Keycloak{URL: "http://127.0.0.1:1", Key: config.NewSecret(strings.Repeat("a", 64)), SetupSecret: config.NewSecret(testSetupSecret)}
	if _, err := ensure(t, cfg); err == nil || isStatus(err, http.StatusUnauthorized) {
		t.Errorf("EnsureRealm() = %v, want a connection error", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s, err := New(cfg, testPortal, noMail, "hu", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureRealm(ctx); err == nil {
		t.Error("EnsureRealm() with an ended context = nil, want an error")
	}
}

func TestTheMailServerIsPassedOnWithoutItsPassword(t *testing.T) {
	cfg := fresh(t)
	mail := config.Mail{
		Host: "mail.example.org", Port: 587, Encryption: config.MailStartTLS, User: "gopura", From: "gopura@example.org",
	}
	if log, err := ensureWithMail(t, cfg, mail); err != nil {
		t.Fatalf("EnsureRealm() = %v, log: %s", err, log)
	}
	a := administrator(t)
	var present object
	do(t, a, http.MethodGet, "/admin/realms/gopura", nil, &present)
	want := object{ //nolint:gosec // The place of the password, not a password.
		"host": "mail.example.org", "port": "587", "starttls": "true", "auth": "true", "user": "gopura",
		"password": "${vault.mail}", "from": "gopura@example.org", "fromDisplayName": "Gopura",
	}
	if !reflect.DeepEqual(present["smtpServer"], want) {
		t.Errorf("smtpServer = %v, want %v", present["smtpServer"], want)
	}
	if present["resetPasswordAllowed"] != true {
		t.Error("nobody can ask for a new password")
	}
	if log, err := ensureWithMail(t, cfg, mail); err != nil || strings.Contains(log, "level=") {
		t.Errorf("the second start: %v, logged %q, want no change", err, log)
	}

	// Somebody removes the mail server.
	mustEnsure(t, cfg)
	do(t, a, http.MethodGet, "/admin/realms/gopura", nil, &present)
	if len(present["smtpServer"].(object)) != 0 || present["resetPasswordAllowed"] != false {
		t.Errorf("without a mail server: smtpServer = %v, resetPasswordAllowed = %v", present["smtpServer"], present["resetPasswordAllowed"])
	}
}

func TestMailServer(t *testing.T) {
	for _, test := range []struct{ encryption, ssl, starttls string }{
		{config.MailStartTLS, "", "true"}, {config.MailTLS, "true", ""}, {config.MailNone, "", ""},
	} {
		server := mailServer(config.Mail{Host: "mail", Port: 25, Encryption: test.encryption, From: "a@example.org"})
		for name, want := range map[string]string{"ssl": test.ssl, "starttls": test.starttls, "auth": "", "password": ""} {
			if have, _ := server[name].(string); have != want {
				t.Errorf("%s: %s = %q, want %q", test.encryption, name, have, want)
			}
		}
	}
}

func TestAForgottenPasswordReplacesOnlyThePassword(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	a := administrator(t)
	const authentication = "/admin/realms/gopura/authentication"
	const flow = authentication + "/flows/reset%20credentials/executions"
	steps := func() map[string]object {
		var list []object
		do(t, a, http.MethodGet, flow, nil, &list)
		found := map[string]object{}
		for _, step := range list {
			found[step["displayName"].(string)] = step
		}
		return found
	}
	check := func() {
		t.Helper()
		found := steps()
		if have := found["Reset - Conditional OTP"]["requirement"]; have != "DISABLED" {
			t.Errorf("a new second factor is %v, want DISABLED", have)
		}
		var settings object
		do(t, a, http.MethodGet, authentication+"/config/"+found["Send Reset Email"]["authenticationConfig"].(string), nil, &settings)
		if have := settings["config"].(object)["force-login"]; have != "true" {
			t.Errorf("force-login = %v, want true", have)
		}
	}
	check()

	// Somebody changes it by hand.
	found := steps()
	found["Reset - Conditional OTP"]["requirement"] = "CONDITIONAL"
	do(t, a, http.MethodPut, flow, found["Reset - Conditional OTP"], nil)
	id := found["Send Reset Email"]["authenticationConfig"].(string)
	do(t, a, http.MethodPut, authentication+"/config/"+id,
		object{"id": id, "alias": "gopura-reset", "config": object{"force-login": "false"}}, nil)
	if log := mustEnsure(t, cfg); strings.Count(log, "forgotten password") != 2 {
		t.Errorf("log = %q, want both corrections", log)
	}
	check()
}

func TestEverybodyNeedsASecondFactor(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	a := administrator(t)
	const path = "/admin/realms/gopura/authentication"
	type key struct{ flow, step string }
	wanted := map[key]string{
		{"browser", "Browser - Conditional 2FA"}:             "CONDITIONAL",
		{"browser", "Condition - user configured"}:           "DISABLED",
		{"browser", "Condition - credential"}:                "REQUIRED",
		{"browser", "OTP Form"}:                              "REQUIRED",
		{"browser", "WebAuthn Authenticator"}:                "DISABLED",
		{"browser", "Recovery Authentication Code Form"}:     "DISABLED",
		{"direct%20grant", "Direct Grant - Conditional OTP"}: "REQUIRED",
		{"direct%20grant", "Condition - user configured"}:    "DISABLED",
		{"direct%20grant", "OTP"}:                            "REQUIRED",
	}
	tasks := map[string]bool{
		"CONFIGURE_TOTP": true, "UPDATE_PASSWORD": true, "webauthn-register-passwordless": true,
		"delete_credential": false, "webauthn-register": false, "CONFIGURE_RECOVERY_AUTHN_CODES": false,
		"UPDATE_PROFILE": false,
	}
	// The last step of a name counts: an earlier group of the browser has a condition of the same name.
	steps := func() map[key]object {
		found := map[key]object{}
		for _, flow := range []string{"browser", "direct%20grant"} {
			var list []object
			do(t, a, http.MethodGet, path+"/flows/"+flow+"/executions", nil, &list)
			for _, step := range list {
				found[key{flow, step["displayName"].(string)}] = step
			}
		}
		return found
	}
	check := func() {
		t.Helper()
		found := steps()
		for step, want := range wanted {
			if have := found[step]["requirement"]; have != want {
				t.Errorf("%v is %v, want %s", step, have, want)
			}
		}
		var settings object
		id := found[key{"browser", "Condition - credential"}]["authenticationConfig"].(string)
		do(t, a, http.MethodGet, path+"/config/"+id, nil, &settings)
		if !reflect.DeepEqual(settings["config"], passkeyIsEnough) {
			t.Errorf("who needs no code: %v", settings["config"])
		}
		for alias, want := range tasks {
			var task object
			do(t, a, http.MethodGet, path+"/required-actions/"+alias, nil, &task)
			if task["enabled"] != want {
				t.Errorf("task %s: enabled = %v, want %v", alias, task["enabled"], want)
			}
			if config, _ := task["config"].(object); want && config["max_auth_age"] != "300" {
				t.Errorf("task %s: it opens %v seconds after a sign-in, want 300", alias, config["max_auth_age"])
			}
		}
	}
	check()

	// Somebody changes it by hand.
	found := steps()
	for step, requirement := range map[key]string{
		{"browser", "Browser - Conditional 2FA"}:             "DISABLED",
		{"browser", "Condition - user configured"}:           "REQUIRED",
		{"browser", "Condition - credential"}:                "DISABLED",
		{"browser", "OTP Form"}:                              "ALTERNATIVE",
		{"browser", "WebAuthn Authenticator"}:                "ALTERNATIVE",
		{"direct%20grant", "Direct Grant - Conditional OTP"}: "CONDITIONAL",
		{"direct%20grant", "Condition - user configured"}:    "REQUIRED",
	} {
		found[step]["requirement"] = requirement
		do(t, a, http.MethodPut, path+"/flows/"+step.flow+"/executions", found[step], nil)
	}
	id := found[key{"browser", "Condition - credential"}]["authenticationConfig"].(string)
	do(t, a, http.MethodPut, path+"/config/"+id,
		object{"id": id, "alias": "changed", "config": object{"credentials": "webauthn-passwordless", "included": "true"}}, nil) //nolint:gosec // The name of a kind, not a secret.
	for alias, want := range tasks {
		var task object
		do(t, a, http.MethodGet, path+"/required-actions/"+alias, nil, &task)
		task["enabled"], task["config"] = !want, object{"max_auth_age": "36000"}
		do(t, a, http.MethodPut, path+"/required-actions/"+alias, task, nil)
	}
	if log := mustEnsure(t, cfg); strings.Count(log, "second factor") != 15 {
		t.Errorf("log = %q, want all corrections", log)
	}
	check()
}

func TestAnUnknownWayToASecondFactorIsRefused(t *testing.T) {
	step := func(level int, provider, requirement string) object {
		return object{"level": level, "providerId": provider, "displayName": provider, "requirement": requirement}
	}
	group := step(0, "", "CONDITIONAL")
	condition, code := step(1, "condition", "REQUIRED"), step(1, "code", "ALTERNATIVE")
	for name, test := range map[string]struct {
		steps []object
		known bool
	}{
		"as expected":        {[]object{group, condition, code, step(0, "after", "REQUIRED")}, true},
		"nothing":            {nil, false},
		"without a group":    {[]object{code}, false},
		"with a further one": {[]object{group, condition, code, step(1, "new", "ALTERNATIVE")}, false},
		"one is missing":     {[]object{group, code}, false},
		"one is there twice": {[]object{group, condition, code, code}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var changes []string
			own := answering(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					_ = json.NewEncoder(w).Encode(test.steps)
					return
				}
				var step object
				_ = json.NewDecoder(r.Body).Decode(&step)
				changes = append(changes, fmt.Sprint(step["providerId"], " ", step["requirement"]))
				w.WriteHeader(http.StatusNoContent)
			})
			s := &Service{logger: slog.New(slog.DiscardHandler)}
			err := s.correctFactorSteps(t.Context(), own, "/", "code", "CONDITIONAL", map[string]string{"condition": "DISABLED", "code": "REQUIRED"})
			if (err == nil) != test.known {
				t.Errorf("error = %v", err)
			}
			// What is switched off comes last, and nothing changes in an unknown flow.
			want := []string{"code REQUIRED", "condition DISABLED"}
			if !test.known {
				want = nil
			}
			if !slices.Equal(changes, want) {
				t.Errorf("changes = %q, want %q", changes, want)
			}
		})
	}
}

// ask opens the sign-in like a browser that the portal has sent. It returns the status and the address it is sent to.
func ask(t *testing.T, cfg config.Keycloak, change map[string]string) (int, string) {
	t.Helper()
	form := url.Values{
		"client_id": {portalClient}, "response_type": {"code"}, "scope": {"openid"}, "state": {"state"}, "nonce": {"nonce"},
		"redirect_uri":   {testPortal + callbackPath},
		"code_challenge": {encode(make([]byte, 32))}, "code_challenge_method": {"S256"},
	}
	for name, value := range change {
		form.Set(name, value)
		if value == "" {
			form.Del(name)
		}
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, cfg.URL+"/realms/gopura/protocol/openid-connect/auth?"+form.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := newClient(cfg.URL).http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	return response.StatusCode, response.Header.Get("Location")
}

func TestPeopleSignInOnlyForThePortalAndWithPKCE(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	for name, change := range map[string]map[string]string{
		"another host":     {"redirect_uri": "https://other.test" + callbackPath},
		"another page":     {"redirect_uri": testPortal + "/"},
		"a longer address": {"redirect_uri": testPortal + callbackPath + "/more"},
		"a question":       {"redirect_uri": testPortal + callbackPath + "?next=x"},
	} {
		if status, location := ask(t, cfg, change); status != http.StatusBadRequest || location != "" {
			t.Errorf("%s: %d to %q, want 400", name, status, location)
		}
	}
	for name, change := range map[string]map[string]string{
		"no PKCE":          {"code_challenge": "", "code_challenge_method": ""},
		"PKCE in clear":    {"code_challenge_method": "plain"},
		"a token directly": {"response_type": "token"},
		"both at once":     {"response_type": "code id_token"},
		"a lasting token":  {"scope": "openid offline_access"},
		"more rights":      {"scope": "openid roles"},
	} {
		if status, location := ask(t, cfg, change); status != http.StatusFound || !strings.Contains(location, "error=") {
			t.Errorf("%s: %d to %q, want an error for the portal", name, status, location)
		}
	}
	if status, _ := ask(t, cfg, nil); status != http.StatusOK {
		t.Errorf("the sign-in answers %d, want 200", status)
	}
}

func TestThePortalSignsPeopleInOnlyWithItsOwnKey(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	c := newClient(cfg.URL)
	audience, err := c.issuer(t.Context(), realm)
	if err != nil {
		t.Fatal(err)
	}
	// try sends a wrong code. The engine looks at it only after it has accepted the portal.
	try := func(grant, key, purpose string) error {
		s, err := newSigner(key, purpose)
		if err != nil {
			t.Fatal(err)
		}
		assertion, err := s.assertion(portalClient, audience, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.token(t.Context(), realm, url.Values{
			"grant_type": {grant}, "client_id": {portalClient}, "code": {"wrong"}, "redirect_uri": {testPortal + callbackPath},
			"code_verifier": {strings.Repeat("a", 43)}, "username": {"x"}, "password": {"x"},
			"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"}, "client_assertion": {assertion},
		})
		return err
	}
	for name, err := range map[string]error{
		"another installation": try("authorization_code", strings.Repeat("b", 64), portalPurpose),
		"the service account":  try("authorization_code", cfg.Key.Reveal(), servicePurpose),
	} {
		if !isStatus(err, http.StatusUnauthorized) && !isStatus(err, http.StatusBadRequest) || !strings.Contains(err.Error(), "invalid_client") {
			t.Errorf("with the key of %s: %v, want invalid_client", name, err)
		}
	}
	if err := try("authorization_code", cfg.Key.Reveal(), portalPurpose); !isStatus(err, http.StatusBadRequest) || !strings.Contains(err.Error(), "invalid_grant") {
		t.Errorf("with its own key: %v, want only the code refused", err)
	}
	for _, grant := range []string{"password", "client_credentials"} {
		if err := try(grant, cfg.Key.Reveal(), portalPurpose); err == nil || !strings.Contains(err.Error(), "unauthorized_client") {
			t.Errorf("%s: %v, want unauthorized_client", grant, err)
		}
	}
}

func TestThePortalIsCorrectedInTheEngine(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	a := administrator(t)
	path := "/admin/realms/gopura/clients/" + clientID(t, a, realm, portalClient)
	var present object
	do(t, a, http.MethodGet, path, nil, &present)
	present["redirectUris"] = []any{"*"}
	present["publicClient"] = true
	present["directAccessGrantsEnabled"] = true
	present["bearerOnly"] = true
	var flows []object
	do(t, a, http.MethodGet, "/admin/realms/gopura/authentication/flows", nil, &flows)
	for _, flow := range flows {
		if flow["alias"] == "direct grant" {
			present["authenticationFlowBindingOverrides"] = object{"browser": flow["id"]}
		}
	}
	for name, value := range map[string]string{
		"pkce.code.challenge.method": "", "standard.token.exchange.enabled": "true",
		"oauth2.device.authorization.grant.enabled": "true", "oidc.ciba.grant.enabled": "true",
		// Whoever holds the key at this address would be the portal.
		"use.jwks.url": "true", "jwks.url": "https://other.test/keys", "use.jwks.string": "false",
	} {
		present["attributes"].(object)[name] = value
	}
	// Something that somebody has added, and that is none of our business.
	present["description"] = "ours"
	do(t, a, http.MethodPut, path, present, nil)
	var scopes []object
	do(t, a, http.MethodGet, "/admin/realms/gopura/client-scopes", nil, &scopes)
	for _, scope := range scopes {
		id := scope["id"].(string)
		switch scope["name"] {
		case "email":
			do(t, a, http.MethodDelete, path+"/default-client-scopes/"+id, nil, nil)
		case adminScope:
			do(t, a, http.MethodPut, path+"/default-client-scopes/"+id, nil, nil)
		case "offline_access":
			do(t, a, http.MethodPut, path+"/optional-client-scopes/"+id, nil, nil)
		}
	}
	log := mustEnsure(t, cfg)
	for _, name := range []string{
		"redirectUris", "publicClient", "bearerOnly", "directAccessGrantsEnabled", "authenticationFlowBindingOverrides",
		"pkce.code.challenge.method", "standard.token.exchange.enabled", "oauth2.device.authorization.grant.enabled",
		"oidc.ciba.grant.enabled", "use.jwks.url", "use.jwks.string", "scope=email", "scope=" + adminScope, "scope=offline_access",
	} {
		if !strings.Contains(log, name) {
			t.Errorf("log = %q, want it to name %s", log, name)
		}
	}
	if status, _ := ask(t, cfg, map[string]string{"redirect_uri": "https://other.test/"}); status != http.StatusBadRequest {
		t.Errorf("another address answers %d after the correction, want 400", status)
	}
	if status, location := ask(t, cfg, map[string]string{"scope": "openid offline_access"}); status != http.StatusFound || !strings.Contains(location, "error=invalid_scope") {
		t.Errorf("a lasting token after the correction: %d to %q, want it refused", status, location)
	}
	if status, _ := ask(t, cfg, nil); status != http.StatusOK {
		t.Errorf("the sign-in answers %d after the correction, want 200", status)
	}
	do(t, a, http.MethodGet, path, nil, &present)
	if flows, _ := present["authenticationFlowBindingOverrides"].(object); len(flows) != 0 {
		t.Errorf("the portal still has its own steps: %v", flows)
	}
	if present["description"] != "ours" {
		t.Error("the correction removed another setting")
	}
	if log := mustEnsure(t, cfg); strings.Contains(log, "level=") {
		t.Errorf("the next start logged %q, want no change", log)
	}
}

// An installation from before the portal could sign people in has only its account, and one round must be enough.
func TestAnUpdateAddsThePortal(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	a := administrator(t)
	do(t, a, http.MethodDelete, "/admin/realms/gopura/clients/"+clientID(t, a, realm, portalClient), nil, nil)
	mustEnsure(t, cfg)
	if status, _ := ask(t, cfg, nil); status != http.StatusOK {
		t.Errorf("the sign-in answers %d, want 200", status)
	}
	if status, location := ask(t, cfg, map[string]string{"scope": "openid offline_access"}); status != http.StatusFound || !strings.Contains(location, "error=invalid_scope") {
		t.Errorf("a lasting token: %d to %q, want it refused", status, location)
	}
	if log := mustEnsure(t, cfg); strings.Contains(log, "level=") {
		t.Errorf("the next start logged %q, want no change", log)
	}
}
