package keycloak

import (
	"encoding/base64"
	"encoding/xml"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/beevik/etree"
	"github.com/crewjam/saml"
)

const (
	archiveID = "0194d3a0-0000-7000-8000-000000000003"
	sha256RSA = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
)

func archive() Application {
	return Application{
		ID: archiveID, Key: "archive", EntityID: "https://archive.test/metadata", Enabled: true, URL: "https://archive.test/",
		RedirectURIs: []string{"https://archive.test/saml/b", "https://archive.test/saml/a"},
		Roles:        []Role{{ID: "archive-reader", Key: "reader"}, {ID: "archive-keeper", Key: "Keeper.2"}},
	}
}

// providerOf is the side of the application, as the metadata of the engine sets it up. It checks every answer.
func providerOf(t *testing.T, s *Service, application Application) *saml.ServiceProvider {
	t.Helper()
	response := browse(t, s)(http.MethodGet, testPortal+"/realms/gopura/protocol/saml/descriptor", nil)
	defer func() { _ = response.Body.Close() }()
	var metadata saml.EntityDescriptor
	if err := xml.NewDecoder(response.Body).Decode(&metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.EntityID != s.Issuer() {
		t.Errorf("the engine names itself %q, want %q", metadata.EntityID, s.Issuer())
	}
	address, err := url.Parse(application.RedirectURIs[0])
	if err != nil {
		t.Fatal(err)
	}
	return &saml.ServiceProvider{EntityID: application.EntityID, AcsURL: *address, IDPMetadata: &metadata, AuthnNameIDFormat: saml.UnspecifiedNameIDFormat}
}

// askAt returns the question of an application, and its ID.
func askAt(t *testing.T, provider *saml.ServiceProvider, change func(*saml.AuthnRequest)) (address, id string) {
	t.Helper()
	question, err := provider.MakeAuthenticationRequest(provider.GetSSOBindingLocation(saml.HTTPRedirectBinding), saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(question)
	}
	target, err := question.Redirect("state", provider)
	if err != nil {
		t.Fatal(err)
	}
	return target.String(), question.ID
}

func statusAt(t *testing.T, s *Service, address string) int {
	t.Helper()
	response := browse(t, s)(http.MethodGet, address, nil)
	_ = response.Body.Close()
	return response.StatusCode
}

var hidden = regexp.MustCompile(`(?i)name="SAML(?:Response|art)"\s+value="([^"]+)"`)

// answerAt signs Jane in at an application, and returns where the answer goes, and the answer.
func answerAt(t *testing.T, s *Service, address string) (target string, answer []byte) {
	t.Helper()
	request := browse(t, s)
	page := request(http.MethodGet, address, nil)
	page = request(http.MethodPost, form(t, page), url.Values{"username": {"jane"}, "password": {testPassword}})
	page = request(http.MethodPost, form(t, page), url.Values{"otp": {code()}})
	content, err := io.ReadAll(page.Body)
	_ = page.Body.Close()
	where, what := action.FindSubmatch(content), hidden.FindSubmatch(content)
	if err != nil || where == nil || what == nil {
		t.Fatalf("no answer for the application: %d, %v", page.StatusCode, err)
	}
	answer, err = base64.StdEncoding.DecodeString(html.UnescapeString(string(what[1])))
	if err != nil {
		t.Fatal(err)
	}
	return html.UnescapeString(string(where[1])), answer
}

// learns signs Jane in, and returns what the application learns after it has checked the answer.
func learns(t *testing.T, s *Service, provider *saml.ServiceProvider) (name string, attributes map[string][]string, answer string) {
	t.Helper()
	address, id := askAt(t, provider, nil)
	target, content := answerAt(t, s, address)
	if target != provider.AcsURL.String() {
		t.Fatalf("the answer goes to %s", target)
	}
	assertion, err := provider.ParseXMLResponse(content, []string{id}, provider.AcsURL)
	if err != nil {
		if wrong, ok := err.(*saml.InvalidResponseError); ok { //nolint:errorlint // Its text says nothing.
			err = wrong.PrivateErr
		}
		t.Fatalf("the application refuses the answer: %v\n%s", err, content)
	}
	attributes = map[string][]string{}
	for _, statement := range assertion.AttributeStatements {
		for _, attribute := range statement.Attributes {
			if _, twice := attributes[attribute.Name]; twice {
				t.Errorf("the attribute %s is there twice", attribute.Name)
			}
			values := []string{}
			for _, value := range attribute.Values {
				values = append(values, value.Value)
			}
			slices.Sort(values)
			attributes[attribute.Name] = values
		}
	}
	return assertion.Subject.NameID.Value, attributes, string(content)
}

func TestAnAssertionCarriesOnlyTheRolesOfItsOwnApplication(t *testing.T) {
	s, a, jane := withJane(t)
	first, other := archive(), archive()
	other.ID, other.Key, other.EntityID, other.RedirectURIs = shopID, "shop", "shop-by-name", []string{"https://shop.test/saml"}
	other.Roles = []Role{{ID: "shop-boss", Key: "boss"}}
	w := wiki()
	groups := setUp(t, s, first)
	join(t, a, jane, setUp(t, s, other)["shop-boss"])
	join(t, a, jane, setUp(t, s, w)["wiki-viewer"])

	// Only roles of other applications: here she is nobody.
	provider := providerOf(t, s, first)
	_, attributes, answer := learns(t, s, provider)
	if len(attributes["roles"]) != 0 || strings.Contains(answer, ">boss<") || strings.Contains(answer, ">viewer<") {
		t.Errorf("without a role the application learns %v", attributes)
	}

	join(t, a, jane, groups["archive-reader"])
	join(t, a, jane, groups["archive-keeper"])
	name, attributes, answer := learns(t, s, provider)
	if name != "jane" {
		t.Errorf("name = %q, want jane", name)
	}
	for attribute, want := range map[string][]string{
		"roles": {"Keeper.2", "reader"}, "preferred_username": {"jane"}, "email": {"jane@example.org"}, "given_name": {"Jane"}, "family_name": {"Doe"},
	} {
		if !slices.Equal(attributes[attribute], want) {
			t.Errorf("%s = %v, want %v", attribute, attributes[attribute], want)
		}
		delete(attributes, attribute)
	}
	if len(attributes) != 0 {
		t.Errorf("the application also learns %v", attributes)
	}
	// The certificate that the portal shows is the one of this signature.
	certificate, err := s.SAMLCertificate(t.Context())
	if err != nil || certificate == "" || !strings.Contains(answer, ">"+certificate+"<") {
		t.Errorf("certificate = %q, %v, but the answer has another one", certificate, err)
	}
	// The answer and the assertion in it, because some applications look only at one of them.
	if signatures := strings.Count(answer, "<dsig:SignatureValue"); signatures != 2 || strings.Count(answer, sha256RSA) != 2 || strings.Contains(answer, "sha1") {
		t.Errorf("%d signatures, want two with %s:\n%s", signatures, sha256RSA, answer)
	}

	if _, attributes, _ := learns(t, s, providerOf(t, s, other)); !slices.Equal(attributes["roles"], []string{"boss"}) {
		t.Errorf("roles in the other application = %v", attributes["roles"])
	}
}

func TestASAMLApplicationGetsAnswersOnlyAtItsOwnAddresses(t *testing.T) {
	s, _, _ := withJane(t)
	setUp(t, s, archive())
	provider := providerOf(t, s, archive())
	for name, change := range map[string]func(*saml.AuthnRequest){
		"another host":     func(q *saml.AuthnRequest) { q.AssertionConsumerServiceURL = "https://other.test/saml/a" },
		"a longer address": func(q *saml.AuthnRequest) { q.AssertionConsumerServiceURL += "/more" },
		"the start page":   func(q *saml.AuthnRequest) { q.AssertionConsumerServiceURL = archive().URL },
		"another name":     func(q *saml.AuthnRequest) { q.Issuer.Value = "https://other.test/" },
		"a code elsewhere": func(q *saml.AuthnRequest) {
			q.ProtocolBinding, q.AssertionConsumerServiceURL = saml.HTTPArtifactBinding, "https://other.test/saml/a"
		},
		"its key": func(q *saml.AuthnRequest) { q.Issuer.Value = archive().Key },
	} {
		if address, _ := askAt(t, provider, change); statusAt(t, s, address) != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, statusAt(t, s, address))
		}
	}
	for name, test := range map[string]struct {
		change func(*saml.AuthnRequest)
		want   string
	}{
		"the second address": {func(q *saml.AuthnRequest) { q.AssertionConsumerServiceURL = archive().RedirectURIs[1] }, archive().RedirectURIs[1]},
		"no address":         {func(q *saml.AuthnRequest) { q.AssertionConsumerServiceURL = "" }, archive().RedirectURIs[0]},
		"a code": {func(q *saml.AuthnRequest) {
			q.ProtocolBinding, q.AssertionConsumerServiceURL = saml.HTTPArtifactBinding, ""
		}, archive().RedirectURIs[0]},
		"in an address": {func(q *saml.AuthnRequest) { q.ProtocolBinding = saml.HTTPRedirectBinding }, archive().RedirectURIs[0]},
	} {
		address, _ := askAt(t, provider, test.change)
		if target, _ := answerAt(t, s, address); target != test.want {
			t.Errorf("%s: the answer goes to %s, want %s", name, target, test.want)
		}
	}
	// Without a question of the application there is no answer.
	if status := statusAt(t, s, testPortal+"/realms/gopura/protocol/saml/clients/archive"); status < http.StatusBadRequest {
		t.Errorf("a sign-in that the application did not ask for: %d", status)
	}
	// And no other way to sign in.
	for _, grant := range []url.Values{
		{"grant_type": {"client_credentials"}},
		{"grant_type": {"password"}, "username": {"jane"}, "password": {testPassword}},
	} {
		grant.Set("client_id", archive().EntityID)
		if response := browse(t, s)(http.MethodPost, testPortal+"/realms/gopura/protocol/openid-connect/token", grant); response.StatusCode < http.StatusBadRequest {
			t.Errorf("%s: %d, want it refused", grant.Get("grant_type"), response.StatusCode)
		}
	}
}

// A program can ask for an assertion with nothing but a password. That would go around the second factor.
func TestAPasswordAloneGivesNoAssertion(t *testing.T) {
	s, a, _ := withJane(t)
	setUp(t, s, archive())
	provider := providerOf(t, s, archive())
	ask := func() string {
		question, err := provider.MakeAuthenticationRequest(provider.GetSSOBindingLocation(saml.SOAPBinding), saml.SOAPBinding, saml.HTTPPostBinding)
		if err != nil {
			t.Fatal(err)
		}
		document := etree.NewDocument()
		document.SetRoot(question.Element())
		content, err := document.WriteToString()
		if err != nil {
			t.Fatal(err)
		}
		body := `<S:Envelope xmlns:S="http://schemas.xmlsoap.org/soap/envelope/"><S:Body>` + content + `</S:Body></S:Envelope>`
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.client.address+"/realms/gopura/protocol/saml", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "text/xml")
		r.SetBasicAuth("jane", testPassword)
		// As it arrives through the proxy. Otherwise the engine refuses it for another reason.
		r.Host = strings.TrimPrefix(testPortal, "https://")
		r.Header.Set("X-Forwarded-Proto", "https")
		response, err := s.client.http.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		answer, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return string(answer)
	}
	if answer := ask(); strings.Contains(answer, "Assertion ") {
		t.Errorf("a password alone gives %s", answer)
	}
	// Somebody allows it in the engine. Otherwise the test would prove nothing.
	path := clients + "/" + archiveID
	var present object
	do(t, a, http.MethodGet, path, nil, &present)
	present["attributes"].(object)["saml.allow.ecp.flow"] = "true"
	do(t, a, http.MethodPut, path, present, nil)
	if answer := ask(); !strings.Contains(answer, "Assertion ") {
		t.Errorf("the question of this test is wrong: %s", answer)
	}
	setUp(t, s, archive())
	if answer := ask(); strings.Contains(answer, "Assertion ") {
		t.Errorf("after the correction a password alone gives %s", answer)
	}
}

func TestSettingUpASAMLApplicationAgainCorrectsIt(t *testing.T) {
	s, a, jane := withJane(t)
	join(t, a, jane, setUp(t, s, archive())["archive-reader"])
	path := clients + "/" + archiveID
	var before, present, after object
	do(t, a, http.MethodGet, path, nil, &before)
	setUp(t, s, archive())
	do(t, a, http.MethodGet, path, nil, &present)
	if wrong := different(present, before); len(wrong) != 0 {
		t.Errorf("without a difference it changed %v", wrong)
	}
	present["fullScopeAllowed"] = true
	present["redirectUris"] = []string{"*"}
	present["adminUrl"] = "https://other.test/"
	attributes := present["attributes"].(object)
	logout := []string{"post", "redirect", "soap", "artifact"}
	for _, binding := range logout {
		attributes["saml_single_logout_service_url_"+binding] = "https://other.test/"
	}
	attributes["saml.assertion.signature"], attributes["saml.signature.algorithm"] = "false", "RSA_SHA1"
	attributes["saml_idp_initiated_sso_url_name"] = "archive"
	do(t, a, http.MethodPut, path, present, nil)
	mapper := present["protocolMappers"].([]any)[0].(object)
	do(t, a, http.MethodDelete, path+"/protocol-mappers/models/"+mapper["id"].(string), nil, nil)
	do(t, a, http.MethodPost, path+"/protocol-mappers/models", object{
		"name": "more", "protocol": "saml", "protocolMapper": "saml-group-membership-mapper", "config": object{"attribute.name": "groups"},
	}, nil)

	// Its name, its addresses and its start can change, its roles stay.
	changed := archive()
	changed.EntityID, changed.RedirectURIs = "archive-by-name", []string{"https://archive.test/new"}
	setUp(t, s, changed)
	do(t, a, http.MethodGet, path, nil, &after)
	attributes = after["attributes"].(object)
	if after["fullScopeAllowed"] != false || len(after["protocolMappers"].([]any)) != 5 || attributes["saml.assertion.signature"] != "true" ||
		attributes["saml.signature.algorithm"] != "RSA_SHA256" || (attributes["saml_idp_initiated_sso_url_name"] != nil && attributes["saml_idp_initiated_sso_url_name"] != "") {
		t.Errorf("client = %v", after)
	}
	if after["adminUrl"] != nil && after["adminUrl"] != "" {
		t.Errorf("messages go to %v", after["adminUrl"])
	}
	for _, binding := range logout {
		if address := attributes["saml_single_logout_service_url_"+binding]; address != nil && address != "" {
			t.Errorf("messages about signing out go to %v", address)
		}
	}
	if _, attributes, _ := learns(t, s, providerOf(t, s, changed)); !slices.Equal(attributes["roles"], []string{"reader"}) || len(attributes) != 5 {
		t.Errorf("attributes = %v", attributes)
	}
	if address, _ := askAt(t, providerOf(t, s, archive()), nil); statusAt(t, s, address) != http.StatusBadRequest {
		t.Error("the earlier name still works")
	}
	changed.Enabled = false
	setUp(t, s, changed)
	if address, _ := askAt(t, providerOf(t, s, changed), nil); statusAt(t, s, address) != http.StatusBadRequest {
		t.Error("the sign-in of a retired application opens")
	}
}

// With SAML the roles arrive by their names alone, so one of another application looks like an own one.
func TestARoleOfAnotherApplicationNeverLooksLikeAnOwnOne(t *testing.T) {
	s, a, jane := withJane(t)
	own := setUp(t, s, archive())
	shop := wiki()
	shop.ID, shop.Key, shop.Roles = shopID, "shop", []Role{{ID: "shop-keeper", Key: "Keeper.2"}, {ID: "shop-helper", Key: "helper"}}
	join(t, a, jane, setUp(t, s, shop)["shop-keeper"])
	join(t, a, jane, own["archive-reader"])
	provider := providerOf(t, s, archive())
	roles := func() []string {
		_, attributes, _ := learns(t, s, provider)
		return attributes["roles"]
	}
	role := func(client, key string) object {
		var found object
		do(t, a, http.MethodGet, clients+"/"+client+"/roles/"+key, nil, &found)
		return found
	}
	var offline object
	do(t, a, http.MethodGet, "/admin/realms/gopura/roles/offline_access", nil, &offline)

	// Somebody lets it see roles from elsewhere, and puts others into one of its own.
	scope := clients + "/" + archiveID + "/scope-mappings"
	do(t, a, http.MethodPost, scope+"/clients/"+shopID, []object{role(shopID, "Keeper.2")}, nil)
	do(t, a, http.MethodPost, scope+"/realm", []object{offline}, nil)
	if got := roles(); !slices.Contains(got, "Keeper.2") {
		t.Errorf("the change of this test does nothing: %v", got)
	}
	do(t, a, http.MethodPost, clients+"/"+archiveID+"/roles/reader/composites", []object{role(archiveID, "Keeper.2"), role(shopID, "helper"), offline}, nil)
	setUp(t, s, archive())
	if got := roles(); !slices.Equal(got, []string{"reader"}) {
		t.Errorf("roles = %v, want only reader", got)
	}
}

func TestARetiredApplicationIsClosedAlsoIfItsNewNameIsTaken(t *testing.T) {
	s, a, _ := withJane(t)
	setUp(t, s, archive())
	do(t, a, http.MethodPost, clients, object{"clientId": "by-hand", "protocol": "saml"}, nil)
	for _, name := range []string{"by-hand", "account", "gopura-portal"} {
		taken := archive()
		taken.EntityID = name
		if _, _, err := s.SetUpApplication(t.Context(), taken); !errors.Is(err, ErrForeign) {
			t.Errorf("%s: %v, want ErrForeign", name, err)
		}
		address, _ := askAt(t, providerOf(t, s, archive()), nil)
		if status := statusAt(t, s, address); status != http.StatusOK {
			t.Errorf("%s: %d under the earlier name, want 200", name, status)
		}
		taken.Enabled = false
		if _, _, err := s.SetUpApplication(t.Context(), taken); !errors.Is(err, ErrForeign) {
			t.Errorf("%s, retired: %v, want ErrForeign", name, err)
		}
		if status := statusAt(t, s, address); status != http.StatusBadRequest {
			t.Errorf("%s, retired: %d, want 400", name, status)
		}
		setUp(t, s, archive())
	}
}
