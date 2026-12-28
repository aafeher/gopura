package keycloak

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aafeher/gopura/internal/config"
)

var noMail = config.Mail{}

func ensure(t *testing.T, cfg config.Keycloak) (string, error) {
	t.Helper()
	return ensureWithMail(t, cfg, noMail)
}

func ensureWithMail(t *testing.T, cfg config.Keycloak, mail config.Mail) (string, error) {
	t.Helper()
	var log bytes.Buffer
	s, err := New(cfg, mail, slog.New(slog.NewTextHandler(&log, nil)))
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
	s, err := New(cfg, noMail, slog.New(slog.DiscardHandler))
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
		"resetCredentialsFlow": "copy", "actionTokenGeneratedByUserLifespan": 999999, "bruteForceProtected": false, "waitIncrementSeconds": 0, "registrationAllowed": true, "ssoSessionMaxLifespan": 999999,
		"passwordPolicy": "length(1)", "displayNameHtml": "Keycloak", "defaultSignatureAlgorithm": "RS256",
		"loginTheme": "", "emailTheme": "", "resetPasswordAllowed": true, "supportedLocales": []any{"de"},
	}, nil)
	console := clientID(t, a, "gopura", "account-console")
	do(t, a, http.MethodPut, "/admin/realms/gopura/clients/"+console, object{"clientId": "account-console", "enabled": true}, nil)
	log := mustEnsure(t, cfg)
	for _, name := range []string{
		"bruteForceProtected", "waitIncrementSeconds", "registrationAllowed", "ssoSessionMaxLifespan", "passwordPolicy", "displayNameHtml",
		"resetCredentialsFlow", "actionTokenGeneratedByUserLifespan", "defaultSignatureAlgorithm", "loginTheme", "emailTheme", "resetPasswordAllowed", "supportedLocales", "account-console",
	} {
		if !strings.Contains(log, name) {
			t.Errorf("log = %q, want it to name %s", log, name)
		}
	}
	var realm, client object
	do(t, a, http.MethodGet, "/admin/realms/gopura", nil, &realm)
	if wrong := different(realm, realmSettings(noMail)); len(wrong) != 0 {
		t.Errorf("still different: %v", wrong)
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
	s, err := New(cfg, noMail, slog.New(slog.DiscardHandler))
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
