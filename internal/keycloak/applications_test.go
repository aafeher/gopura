package keycloak

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	wikiID  = "0194d3a0-0000-7000-8000-000000000001"
	shopID  = "0194d3a0-0000-7000-8000-000000000002"
	wikiURL = "https://wiki.test/"
)

func wiki() Application {
	return Application{
		ID: wikiID, Key: "wiki", Enabled: true, URL: wikiURL, RedirectURIs: []string{wikiURL + "b", wikiURL + "a"}, PKCE: true, SignatureAlgorithm: "ES256",
		Roles: []Role{{ID: "wiki-viewer", Key: "viewer"}, {ID: "wiki-editor", Key: "Editor.2"}},
	}
}

func setUp(t *testing.T, s *Service, application Application) map[string]string {
	t.Helper()
	client, groups, err := s.SetUpApplication(t.Context(), application)
	if err != nil || client != application.ID || len(groups) != len(application.Roles) {
		t.Fatalf("SetUpApplication() = %q, %v, %v", client, groups, err)
	}
	return groups
}

func join(t *testing.T, a *session, person, group string) {
	t.Helper()
	do(t, a, http.MethodPut, users+"/"+person+"/groups/"+group, nil, nil)
}

const testVerifier = "a-verifier-of-the-tests-that-is-long-enough-for-pkce"

// signInAt returns the address where an application begins a sign-in, with these changes.
func signInAt(application Application, change url.Values) string {
	challenge := sha256.Sum256([]byte(testVerifier))
	form := url.Values{
		"client_id": {application.Key}, "response_type": {"code"}, "scope": {"openid"}, "state": {"state"}, "nonce": {"nonce"},
		"redirect_uri": {application.RedirectURIs[0]}, "code_challenge": {encode(challenge[:])}, "code_challenge_method": {"S256"},
	}
	maps.Copy(form, change)
	return testPortal + "/realms/gopura/protocol/openid-connect/auth?" + form.Encode()
}

// openAt asks for a sign-in at an application, and returns the answer to the browser.
func openAt(t *testing.T, s *Service, application Application, change url.Values) *http.Response {
	t.Helper()
	response := browse(t, s)(http.MethodGet, signInAt(application, change), nil)
	_ = response.Body.Close()
	return response
}

// tokensAt signs Jane in at an application, and returns what the application learns: from the ID token, the access token and
// the address for questions about her, and the ID token itself.
func tokensAt(t *testing.T, s *Service, a *session, application Application) (idToken string, claims []object) {
	t.Helper()
	request := browse(t, s)
	page := request(http.MethodGet, signInAt(application, nil), nil)
	page = request(http.MethodPost, form(t, page), url.Values{"username": {"jane"}, "password": {testPassword}})
	back := request(http.MethodPost, form(t, page), url.Values{"otp": {code()}})
	_ = back.Body.Close()
	location, err := back.Location()
	if err != nil || !strings.HasPrefix(location.String(), application.RedirectURIs[0]+"?") {
		t.Fatalf("after the code: %d to %v, %v", back.StatusCode, location, err)
	}
	var secret struct {
		Value string `json:"value"`
	}
	do(t, a, http.MethodGet, clients+"/"+application.ID+"/client-secret", nil, &secret)
	if len(secret.Value) < 32 {
		t.Fatalf("the secret has %d characters", len(secret.Value))
	}
	var tokens struct {
		ID     string `json:"id_token"`
		Access string `json:"access_token"`
	}
	exchange := func(secret string) error {
		return s.client.send(t.Context(), http.MethodPost, "/realms/gopura/protocol/openid-connect/token", "application/x-www-form-urlencoded", "",
			strings.NewReader(url.Values{
				"grant_type": {"authorization_code"}, "code": {location.Query().Get("code")}, "redirect_uri": {application.RedirectURIs[0]},
				"client_id": {application.Key}, "client_secret": {secret}, "code_verifier": {testVerifier},
			}.Encode()), &tokens)
	}
	if err := exchange("wrong"); err == nil {
		t.Fatal("the engine gives tokens to an application with a wrong secret")
	}
	if err := exchange(secret.Value); err != nil {
		t.Fatal(err)
	}
	var info object
	if err := s.client.send(t.Context(), http.MethodGet, "/realms/gopura/protocol/openid-connect/userinfo", "", tokens.Access, nil, &info); err != nil {
		t.Fatal(err)
	}
	return tokens.ID, []object{part(t, tokens.ID, 1), part(t, tokens.Access, 1), info}
}

func part(t *testing.T, token string, i int) object {
	t.Helper()
	content, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[i])
	var claims object
	if err == nil {
		err = json.Unmarshal(content, &claims)
	}
	if err != nil {
		t.Fatal(err)
	}
	return claims
}

func rolesIn(claims object) []string {
	var roles []string
	values, _ := claims["roles"].([]any)
	for _, value := range values {
		roles = append(roles, fmt.Sprint(value))
	}
	slices.Sort(roles)
	return roles
}

// named returns the claims as text, without the random ones: any word can turn up in those.
func named(claims object) string {
	claims = maps.Clone(claims)
	for _, random := range []string{"sid", "jti", "at_hash"} {
		delete(claims, random)
	}
	content, _ := json.Marshal(claims)
	return string(content)
}

func TestATokenCarriesOnlyTheRolesOfItsOwnApplication(t *testing.T) {
	s, a, jane := withJane(t)
	w := wiki()
	shop := Application{
		ID: shopID, Key: "shop", Enabled: true, URL: "https://shop.test/", RedirectURIs: []string{"https://shop.test/in"}, SignatureAlgorithm: "RS256",
		Roles: []Role{{ID: "shop-boss", Key: "boss"}},
	}
	wikiGroups, shopGroups := setUp(t, s, w), setUp(t, s, shop)

	// Only the role of another application: here she is nobody.
	join(t, a, jane, shopGroups["shop-boss"])
	_, claims := tokensAt(t, s, a, w)
	for i, c := range claims {
		content := named(c)
		if roles := rolesIn(c); len(roles) != 0 || strings.Contains(content, "boss") || strings.Contains(content, "shop") {
			t.Errorf("answer %d without a role: %s", i, content)
		}
	}

	join(t, a, jane, wikiGroups["wiki-viewer"])
	join(t, a, jane, wikiGroups["wiki-editor"])
	token, claims := tokensAt(t, s, a, w)
	for i, c := range claims {
		content := named(c)
		if roles := rolesIn(c); !slices.Equal(roles, []string{"Editor.2", "viewer"}) || strings.Contains(content, "boss") {
			t.Errorf("answer %d: %s, want the two roles of the wiki", i, content)
		}
		for _, name := range []string{"resource_access", "realm_access", "groups"} {
			if c[name] != nil {
				t.Errorf("answer %d has %s: %s", i, name, content)
			}
		}
	}
	if claims[0]["preferred_username"] != "jane" || claims[0]["email"] != "jane@example.org" || claims[0]["name"] != "Jane Doe" {
		t.Errorf("the application does not learn who it is: %v", claims[0])
	}
	if header := part(t, token, 0); header["alg"] != "ES256" {
		t.Errorf("signed with %v, want ES256", header["alg"])
	}

	token, claims = tokensAt(t, s, a, shop)
	if roles := rolesIn(claims[0]); !slices.Equal(roles, []string{"boss"}) {
		t.Errorf("roles in the shop = %v", roles)
	}
	if header := part(t, token, 0); header["alg"] != "RS256" {
		t.Errorf("signed with %v, want RS256", header["alg"])
	}

	// After signing out people come back to the application, and nowhere else.
	for address, want := range map[string]int{shop.URL: http.StatusFound, shop.RedirectURIs[0]: http.StatusFound, "https://other.test/": http.StatusBadRequest} {
		response := browse(t, s)(http.MethodGet, testPortal+"/realms/gopura/protocol/openid-connect/logout?"+
			url.Values{"id_token_hint": {token}, "post_logout_redirect_uri": {address}}.Encode(), nil)
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("signing out to %s answers %d, want %d", address, response.StatusCode, want)
		}
	}
}

func TestSomebodyJoinsARole(t *testing.T) {
	s, a, jane := withJane(t)
	w := wiki()
	if err := s.JoinRole(t.Context(), jane, w.Key, w.Roles[0]); !errors.Is(err, ErrNotSetUp) {
		t.Errorf("before the application is set up: %v, want ErrNotSetUp", err)
	}
	setUp(t, s, w)
	if err := s.JoinRole(t.Context(), jane, w.Key, Role{ID: "another", Key: w.Roles[0].Key}); !errors.Is(err, ErrForeign) {
		t.Errorf("a role with another ID: %v, want ErrForeign", err)
	}
	if err := s.JoinRole(t.Context(), shopID, w.Key, w.Roles[0]); !errors.Is(err, ErrNoAccount) {
		t.Errorf("without an account: %v, want ErrNoAccount", err)
	}
	for range 2 {
		if err := s.JoinRole(t.Context(), jane, w.Key, w.Roles[0]); err != nil {
			t.Fatal(err)
		}
	}
	if _, claims := tokensAt(t, s, a, w); !slices.Equal(rolesIn(claims[0]), []string{w.Roles[0].Key}) {
		t.Errorf("the token has the roles %v, want only %s", rolesIn(claims[0]), w.Roles[0].Key)
	}
}

func TestAnApplicationSignsInOnlyTheSafeWay(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	s := service(t, cfg)
	setUp(t, s, wiki())
	old := Application{
		ID: shopID, Key: "old", Enabled: true, URL: "https://old.test/", RedirectURIs: []string{"https://old.test/in"}, SignatureAlgorithm: "RS256",
		Roles: []Role{{ID: "old-user", Key: "user"}},
	}
	setUp(t, s, old)
	for name, change := range map[string]url.Values{
		"another host":     {"redirect_uri": {"https://other.test/a"}},
		"a longer address": {"redirect_uri": {wikiURL + "a/more"}},
		"the start page":   {"redirect_uri": {wikiURL}},
	} {
		if response := openAt(t, s, wiki(), change); response.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, response.StatusCode)
		}
	}
	noPKCE := url.Values{"code_challenge": nil, "code_challenge_method": nil}
	for name, change := range map[string]url.Values{
		"no PKCE":          noPKCE,
		"PKCE in clear":    {"code_challenge_method": {"plain"}},
		"a token directly": {"response_type": {"token"}},
		"a lasting token":  {"scope": {"openid offline_access"}},
		"more rights":      {"scope": {"openid roles"}},
	} {
		if response := openAt(t, s, wiki(), change); response.StatusCode != http.StatusFound || !strings.Contains(response.Header.Get("Location"), "error=") {
			t.Errorf("%s: %d to %q, want an error for the application", name, response.StatusCode, response.Header.Get("Location"))
		}
	}
	for name, response := range map[string]*http.Response{
		"with PKCE": openAt(t, s, wiki(), nil), "the second address": openAt(t, s, wiki(), url.Values{"redirect_uri": {wikiURL + "a"}}),
		"an old one": openAt(t, s, old, noPKCE), "an old one with PKCE": openAt(t, s, old, nil),
	} {
		if response.StatusCode != http.StatusOK {
			t.Errorf("%s: %d, want 200", name, response.StatusCode)
		}
	}
}

func TestSettingUpAnApplicationAgainCorrectsIt(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	s, a := service(t, cfg), administrator(t)
	first := setUp(t, s, wiki())
	var log bytes.Buffer
	s.logger = slog.New(slog.NewTextHandler(&log, nil))
	if setUp(t, s, wiki()); log.Len() != 0 {
		t.Errorf("without a difference it logged %s", &log)
	}
	path := clients + "/" + wikiID
	secret := func() string {
		var secret object
		do(t, a, http.MethodGet, path+"/client-secret", nil, &secret)
		return fmt.Sprint(secret["value"])
	}
	before := secret()
	var present object
	do(t, a, http.MethodGet, path, nil, &present)
	present["fullScopeAllowed"] = true
	present["directAccessGrantsEnabled"] = true
	present["redirectUris"] = []string{"*"}
	present["attributes"].(object)["backchannel.logout.url"] = "https://other.test/"
	present["attributes"].(object)["pkce.code.challenge.method"] = ""
	do(t, a, http.MethodPut, path, present, nil)
	mapper := present["protocolMappers"].([]any)[0].(object)
	mapper["config"].(object)["usermodel.clientRoleMapping.clientId"] = ""
	do(t, a, http.MethodPut, fmt.Sprintf("%s/protocol-mappers/models/%s", path, mapper["id"]), mapper, nil)
	do(t, a, http.MethodPost, path+"/protocol-mappers/models", object{
		"name": "more", "protocol": "openid-connect", "protocolMapper": "oidc-group-membership-mapper", "config": object{"claim.name": "groups"},
	}, nil)
	// A role is gone, and its group lost the other one.
	do(t, a, http.MethodDelete, path+"/roles/viewer", nil, nil)

	if again := setUp(t, s, wiki()); again["wiki-viewer"] != first["wiki-viewer"] || again["wiki-editor"] != first["wiki-editor"] {
		t.Errorf("groups = %v, want the same as before, %v", again, first)
	}
	var corrected object
	do(t, a, http.MethodGet, path, nil, &corrected)
	mappers := corrected["protocolMappers"].([]any)
	if len(mappers) != 1 || mappers[0].(object)["config"].(object)["usermodel.clientRoleMapping.clientId"] != "wiki" {
		t.Errorf("mappers = %v", mappers)
	}
	if corrected["fullScopeAllowed"] != false || corrected["directAccessGrantsEnabled"] != false || len(corrected["redirectUris"].([]any)) != 2 ||
		corrected["attributes"].(object)["pkce.code.challenge.method"] != "S256" {
		t.Errorf("client = %v", corrected)
	}
	if address := corrected["attributes"].(object)["backchannel.logout.url"]; address != nil && address != "" {
		t.Errorf("messages about ended sessions go to %v", address)
	}
	if after := secret(); after != before {
		t.Error("the application has another secret, so nobody can sign in there any more")
	}
	for role, group := range first {
		var mapped []object
		do(t, a, http.MethodGet, groups+"/"+group+"/role-mappings/clients/"+wikiID, nil, &mapped)
		if len(mapped) != 1 {
			t.Errorf("the group of %s gives %v", role, mapped)
		}
	}
}

func TestNothingOfSomebodyElseBecomesAnApplication(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	s, a := service(t, cfg), administrator(t)
	refusedAs := func(name string, application Application) {
		t.Helper()
		if _, _, err := s.SetUpApplication(t.Context(), application); !errors.Is(err, ErrForeign) {
			t.Errorf("%s: %v, want ErrForeign", name, err)
		}
	}
	// Every client that is there without an application.
	var present []struct {
		ClientID string `json:"clientId"`
	}
	do(t, a, http.MethodGet, clients, nil, &present)
	if len(present) < 7 {
		t.Fatalf("clients = %v", present)
	}
	for _, client := range present {
		if !IsReserved(client.ClientID) {
			t.Errorf("an application could have the key %s", client.ClientID)
		}
		application := wiki()
		application.Key = client.ClientID
		refusedAs(client.ClientID, application)
	}
	// Somebody made one by hand.
	do(t, a, http.MethodPost, clients, object{"clientId": "wiki", "id": shopID}, nil)
	refusedAs("a client by hand", wiki())
	do(t, a, http.MethodDelete, clients+"/"+shopID, nil, nil)

	// Whoever is in this group would have the role without a decision.
	do(t, a, http.MethodPost, groups, object{"name": "wiki:viewer"}, nil)
	refusedAs("a group by hand", wiki())
	var found []object
	do(t, a, http.MethodGet, groups+"?search=wiki", nil, &found)
	do(t, a, http.MethodPut, groups+"/"+found[0]["id"].(string), object{"name": "wiki:viewer", "attributes": object{roleAttribute: []string{"another"}}}, nil)
	refusedAs("the group of another role", wiki())
}

// The portal can be stopped after every step.
func TestSettingUpAnApplicationGoesOnWhereItStopped(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	s, a := service(t, cfg), administrator(t)
	own, err := s.signIn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.setUpClient(t.Context(), own, wiki()); err != nil {
		t.Fatal(err)
	}
	do(t, a, http.MethodPost, clients+"/"+wikiID+"/roles", object{"name": "viewer"}, nil)
	do(t, a, http.MethodPost, groups, object{"name": "wiki:Editor.2", "attributes": object{roleAttribute: []string{"wiki-editor"}}}, nil)
	for role, group := range setUp(t, s, wiki()) {
		var mapped []object
		do(t, a, http.MethodGet, groups+"/"+group+"/role-mappings/clients/"+wikiID, nil, &mapped)
		if len(mapped) != 1 {
			t.Errorf("the group of %s gives %v", role, mapped)
		}
	}
}

// The API refuses longer ones for this reason.
func TestTheLongestAddressFitsIntoTheEngine(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	application := wiki()
	application.URL += strings.Repeat("a", 255-len(application.URL))
	application.RedirectURIs = []string{application.URL}
	setUp(t, service(t, cfg), application)
}

func TestTheClientSecretIsShownAndRenewed(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	s := service(t, cfg)
	for _, renew := range []bool{false, true} {
		if secret, err := s.ClientSecret(t.Context(), wikiID, renew); !errors.Is(err, ErrNotSetUp) || secret.Reveal() != "" {
			t.Errorf("before the application is there: %v, want ErrNotSetUp", err)
		}
	}
	setUp(t, s, wiki())
	show := func(renew bool) string {
		t.Helper()
		secret, err := s.ClientSecret(t.Context(), wikiID, renew)
		if err != nil || len(secret.Reveal()) < 32 {
			t.Fatalf("ClientSecret() has %d characters, %v", len(secret.Reveal()), err)
		}
		return secret.Reveal()
	}
	// The engine looks at the secret before the code.
	accepted := func(secret string) bool {
		err := s.client.send(t.Context(), http.MethodPost, "/realms/gopura/protocol/openid-connect/token", "application/x-www-form-urlencoded", "",
			strings.NewReader(url.Values{
				"grant_type": {"authorization_code"}, "code": {"none"}, "redirect_uri": {wikiURL + "a"}, "client_id": {"wiki"}, "client_secret": {secret},
			}.Encode()), nil)
		if err == nil {
			t.Fatal("the engine gave tokens for a code that does not exist")
		}
		return isStatus(err, http.StatusBadRequest)
	}
	first := show(false)
	if again := show(false); again != first || !accepted(first) || accepted("wrong") {
		t.Error("showing the secret changed it, or the engine does not accept it")
	}
	second := show(true)
	if second == first || show(false) != second || accepted(first) || !accepted(second) {
		t.Error("the earlier secret still works, or the new one does not")
	}
	// A change of the application is no reason for another secret.
	changed := wiki()
	changed.PKCE = false
	if setUp(t, s, changed); show(false) != second {
		t.Error("the change of the application changed the secret")
	}
}

func TestNobodySignsInToARetiredApplication(t *testing.T) {
	s, a, jane := withJane(t)
	w := wiki()
	join(t, a, jane, setUp(t, s, w)["wiki-viewer"])
	opens := func() bool { return openAt(t, s, w, nil).StatusCode == http.StatusOK }
	if !opens() {
		t.Fatal("nobody can sign in to the application")
	}
	w.Enabled = false
	groups := setUp(t, s, w)
	if opens() {
		t.Error("the sign-in of a retired application opens")
	}
	var members []object
	do(t, a, http.MethodGet, "/admin/realms/gopura/groups/"+groups["wiki-viewer"]+"/members", nil, &members)
	if len(members) != 1 {
		t.Errorf("members = %v, want them kept", members)
	}
	w.Enabled = true
	if setUp(t, s, w); !opens() {
		t.Error("nobody can sign in after the application came back")
	}
	if _, claims := tokensAt(t, s, a, w); !slices.Equal(rolesIn(claims[0]), []string{"viewer"}) {
		t.Errorf("roles = %v", rolesIn(claims[0]))
	}
}

func TestAChangedApplicationTakesTheNewSettings(t *testing.T) {
	s, a, jane := withJane(t)
	w := wiki()
	setUp(t, s, w)
	old := w.RedirectURIs[0]
	w.RedirectURIs, w.URL, w.PKCE, w.SignatureAlgorithm = []string{"https://book.test/in"}, "https://book.test/", false, "RS256"
	w.Roles = append(w.Roles, Role{ID: "wiki-boss", Key: "boss"})
	join(t, a, jane, setUp(t, s, w)["wiki-boss"])
	if status := openAt(t, s, w, url.Values{"redirect_uri": {old}}).StatusCode; status != http.StatusBadRequest {
		t.Errorf("the earlier address: %d, want it refused", status)
	}
	if status := openAt(t, s, w, url.Values{"code_challenge": nil, "code_challenge_method": nil}).StatusCode; status != http.StatusOK {
		t.Errorf("without PKCE: %d", status)
	}
	token, claims := tokensAt(t, s, a, w)
	if header := part(t, token, 0); header["alg"] != "RS256" || !slices.Equal(rolesIn(claims[0]), []string{"boss"}) {
		t.Errorf("header = %v, roles = %v", header, rolesIn(claims[0]))
	}
}

// Two jobs for a new application, after the engine was down for a while.
func TestTwoJobsForANewApplicationDoNotDisturbEachOther(t *testing.T) {
	cfg := fresh(t)
	mustEnsure(t, cfg)
	s := service(t, cfg)
	var both sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		both.Go(func() { _, _, errs[i] = s.SetUpApplication(t.Context(), wiki()) })
	}
	both.Wait()
	for _, err := range errs {
		if errors.Is(err, ErrForeign) {
			t.Errorf("our own application looks like one of somebody else: %v", err)
		}
	}
	setUp(t, s, wiki())
}

func TestWhoeverLosesARoleIsSignedOutEverywhere(t *testing.T) {
	s, a, jane := withJane(t)
	w := wiki()
	setUp(t, s, w)
	lost, kept := w.Roles[0], w.Roles[1]
	for _, role := range []Role{lost, kept} {
		if err := s.JoinRole(t.Context(), jane, w.Key, role); err != nil {
			t.Fatal(err)
		}
	}
	person := signInJane(t, s)
	if err := s.LeaveRole(t.Context(), jane, w.Key, Role{ID: "another", Key: lost.Key}); !errors.Is(err, ErrForeign) {
		t.Errorf("a role with another ID: %v, want ErrForeign", err)
	}
	if err := s.LeaveRole(t.Context(), shopID, w.Key, lost); !errors.Is(err, ErrNoAccount) {
		t.Errorf("without an account: %v, want ErrNoAccount", err)
	}
	if _, err := s.RenewSession(t.Context(), person.RefreshToken.Reveal()); err != nil {
		t.Errorf("her session ends although she has lost nothing: %v", err)
	}
	for range 2 { // It can be repeated.
		if err := s.LeaveRole(t.Context(), jane, w.Key, lost); err != nil {
			t.Fatal(err)
		}
	}
	var sessions []object
	do(t, a, http.MethodGet, users+"/"+jane+"/sessions", nil, &sessions)
	if len(sessions) != 0 {
		t.Errorf("%d sessions are open", len(sessions))
	}
	if _, claims := tokensAt(t, s, a, w); !slices.Equal(rolesIn(claims[0]), []string{kept.Key}) {
		t.Errorf("the token has the roles %v, want only %s", rolesIn(claims[0]), kept.Key)
	}
}

func TestAnApplicationHearsThatASessionHasEnded(t *testing.T) {
	s, a, jane := withJane(t)
	w, shop := wiki(), wiki()
	shop.ID, shop.Key, shop.Roles = shopID, "shop", []Role{{ID: "shop-buyer", Key: "buyer"}}
	w.LogoutURL, shop.LogoutURL = notifyURL+applicationEndedPath, notifyURL+hangingPath
	lost := w.Roles[0]
	join(t, a, jane, setUp(t, s, w)[lost.ID])
	setUp(t, s, shop)
	_, claims := tokensAt(t, s, a, w)
	if err := s.LeaveRole(t.Context(), jane, w.Key, lost); err != nil {
		t.Fatal(err)
	}
	select {
	case message := <-applicationMessages:
		said := part(t, message, 1)
		if said["aud"] != w.Key || said["sub"] != jane || said["sid"] == nil || said["sid"] != claims[0]["sid"] {
			t.Errorf("the application hears %v, want the session %v of %s", said, claims[0]["sid"], jane)
		}
	case <-time.After(10 * time.Second):
		t.Error("the application hears nothing")
	}

	// One that is silent, and one behind a firewall that says nothing, do not keep anybody signed in.
	for _, address := range []string{notifyURL + hangingPath, "https://192.0.2.1/ended"} {
		shop.LogoutURL = address
		setUp(t, s, shop)
		tokensAt(t, s, a, shop)
		begin := time.Now()
		if err := s.LeaveRole(t.Context(), jane, shop.Key, shop.Roles[0]); err != nil {
			t.Errorf("%s does not answer: %v", address, err)
		}
		if took := time.Since(begin); took > 10*time.Second {
			t.Errorf("%s: it took %v", address, took)
		}
		var sessions []object
		do(t, a, http.MethodGet, users+"/"+jane+"/sessions", nil, &sessions)
		if len(sessions) != 0 {
			t.Errorf("%s: %d sessions are open", address, len(sessions))
		}
	}
}
