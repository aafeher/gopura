package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/keycloak"
)

// What a role needs besides its key and its name.
const decided = `"requestable":true,"critical":false,"approvers":[{"kind":"manager"}]`

const wiki = `{"key":"wiki","name":{"hu":"Tudástár","en":"Wiki"},"description":{"hu":"Amit tudunk"},"url":"https://wiki.test/",` +
	`"redirectUris":["https://wiki.test/callback"],"roles":[{"key":"viewer","name":{"hu":"Olvasó"},` + decided + `},{"key":"editor","name":{"hu":"Szerkesztő"},` + decided + `}]}`

const (
	nowhere    = "/applications/0194d3a0-0000-7000-8000-000000000000"
	wikiChange = `{"name":{"hu":"Kézikönyv"},"url":"https://book.test/","redirectUris":["https://book.test/in"],"pkce":false,` +
		`"signatureAlgorithm":"RS256","version":"2026-12-30T09:30:00Z"}`
	roleTexts = `{"name":{"hu":"Vendég"},` + decided + `,"version":"2026-12-30T09:30:00Z"}`
)

// fakeSecrets is the part of the engine that keeps the client secrets.
type fakeSecrets struct {
	calls, renewed int
	err            error
	// certificate is in Base64.
	certificate string
}

func (*fakeSecrets) Issuer() string { return "https://id.example.org/engine" }

func (f *fakeSecrets) ClientSecret(ctx context.Context, _ string, renew bool) (config.Secret, error) {
	if _, ok := ctx.Deadline(); !ok {
		return config.Secret{}, errors.New("it could take forever")
	}
	f.calls++
	if err := ctx.Err(); err != nil {
		return config.Secret{}, err
	}
	if f.err != nil {
		return config.Secret{}, f.err
	}
	if renew {
		f.renewed++
	}
	return config.NewSecret(fmt.Sprintf("hush-%d", f.renewed)), nil
}

func (f *fakeSecrets) SAMLCertificate(ctx context.Context) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		return "", errors.New("it could take forever")
	}
	return f.certificate, f.err
}

func (p *portal) add(body string) ApplicationDetails {
	p.Helper()
	response := p.send(http.MethodPost, "/applications", body, "Content-Type", "application/json")
	var added ApplicationDetails
	if err := json.Unmarshal(response.Body.Bytes(), &added); err != nil || response.Code != http.StatusCreated {
		p.Fatalf("add: %d %s", response.Code, response.Body)
	}
	return added
}

func (p *portal) applications() []Application {
	p.Helper()
	response := p.send(http.MethodGet, "/applications", "")
	var all ApplicationList
	if err := json.Unmarshal(response.Body.Bytes(), &all); err != nil || response.Code != http.StatusOK {
		p.Fatalf("list: %d %s", response.Code, response.Body)
	}
	return all.Applications
}

func TestOnlyAdministratorsSeeAndAddApplications(t *testing.T) {
	p := newPortal(t)
	requests := [][3]string{
		{http.MethodGet, "/applications", ""},
		{http.MethodGet, "/applications/0194d3a0-0000-7000-8000-000000000000", ""},
		{http.MethodPost, "/applications", wiki},
		{http.MethodPut, nowhere, wikiChange},
		{http.MethodPut, nowhere + "/active", `{"active":false}`},
		{http.MethodPost, nowhere + "/roles", `{"key":"boss","name":{"hu":"Főnök"},` + decided + `}`},
		{http.MethodPut, nowhere + "/roles/0194d3a0-0000-7000-8000-000000000000", roleTexts},
		{http.MethodPost, nowhere + "/exclusions", exclusion("0194d3a0-0000-7000-8000-000000000000", "0194d3a0-0000-7000-8000-000000000001", "x")},
		{http.MethodDelete, nowhere + "/exclusions/0194d3a0-0000-7000-8000-000000000000", ""},
		{http.MethodPost, nowhere + "/client-secret", ""},
		{http.MethodPost, nowhere + "/client-secret/renewal", ""},
	}
	for _, r := range requests {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 401, codeSessionMissing)
	}
	p.signIn()
	for _, r := range requests {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 403, codeNotAllowed)
	}
	p.execute("insert into portal_role (person_id, role) select id, 'administrator' from person")
	if all := p.applications(); len(all) != 0 || p.secrets.calls != 0 {
		t.Errorf("somebody without the role added %+v, or asked for a secret %d times", all, p.secrets.calls)
	}
	for _, r := range requests[3:] {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 404, codeNotFound)
	}
}

func TestAddAnApplication(t *testing.T) {
	p := administered(t)
	owner := p.list("").People[0]
	added := p.add(strings.Replace(wiki, `"url"`, `"ownerId":"`+owner.ID+`","url"`, 1))
	if added.Key != "wiki" || added.Name["hu"] != "Tudástár" || added.Name["en"] != "Wiki" || added.Description["hu"] != "Amit tudunk" ||
		added.URL != "https://wiki.test/" || added.Status != "active" || !slices.Equal(added.RedirectURIs, []string{"https://wiki.test/callback"}) {
		t.Errorf("application = %+v", added)
	}
	if !added.PKCE || added.SignatureAlgorithm != "ES256" {
		t.Errorf("PKCE %v, %s, want the safe defaults", added.PKCE, added.SignatureAlgorithm)
	}
	if added.Issuer != "https://id.example.org/engine" {
		t.Errorf("issuer = %q", added.Issuer)
	}
	if added.Ready {
		t.Error("the application is ready before the engine knows it")
	}
	if added.Owner == nil || added.Owner.ID != owner.ID || added.Owner.DisplayName != owner.DisplayName {
		t.Errorf("owner = %+v", added.Owner)
	}
	if len(added.Roles) != 2 || added.Roles[0].Key != "viewer" || added.Roles[1].Key != "editor" || added.Roles[0].Name["hu"] != "Olvasó" {
		t.Errorf("roles = %+v", added.Roles)
	}
	response := p.send(http.MethodGet, "/applications/"+added.ID, "")
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "null") {
		t.Errorf("get: %d %s", response.Code, response.Body)
	}
	if all := p.applications(); len(all) != 1 || all[0].ID != added.ID || all[0].Ready {
		t.Errorf("list = %+v", all)
	}

	// A second click.
	wantProblem(t, p.send(http.MethodPost, "/applications", wiki, "Content-Type", "application/json"), 409, codeKeyTaken)

	old := p.add(strings.Replace(strings.Replace(wiki, `"wiki"`, `"old"`, 1), `"url"`, `"pkce":false,"signatureAlgorithm":"RS256","url"`, 1))
	if old.PKCE || old.SignatureAlgorithm != "RS256" || old.Owner != nil {
		t.Errorf("an old application: PKCE %v, %s, owner %+v", old.PKCE, old.SignatureAlgorithm, old.Owner)
	}
	wantProblem(t, p.send(http.MethodGet, "/applications/0194d3a0-0000-7000-8000-000000000000", ""), 404, codeNotFound)
}

func TestAddressesThatTheEngineDoesNotCall(t *testing.T) {
	for _, host := range []string{
		"localhost", "LOCALHOST", "wiki.localhost", "127.0.0.1", "127.0.0.2", "127.1", "127.0.0.01", "2130706433", "0x7f000001", "0X7F.1",
		"0.0.0.0", "0.1.2.3", "169.254.169.254", "224.0.0.1", "255.255.255.255",
	} {
		if isServerAddress("https://" + host + ":8443/ended") {
			t.Errorf("%s is accepted", host)
		}
	}
	for _, host := range []string{"wiki.test", "wiki", "127.0.0.1.test", "localhost.test", "2.wiki7", "10.0.0.7", "192.168.1.7"} {
		if !isServerAddress("https://" + host + ":8443/ended") {
			t.Errorf("%s is refused", host)
		}
	}
}

func TestApplicationsThatCannotBe(t *testing.T) {
	p := administered(t)
	const callback = `https://wiki.test/callback`
	replace := func(old, changed string) string { return strings.Replace(wiki, old, changed, 1) }
	for body, location := range map[string]string{
		replace(`"wiki"`, `"Wiki"`):                                                                           "body.key",
		replace(`"wiki"`, `"w"`):                                                                              "body.key",
		replace(`"wiki"`, `"wi:ki"`):                                                                          "body.key",
		replace(`"wiki"`, `"wiki-"`):                                                                          "body.key",
		replace(`"hu":"Tudástár",`, ``):                                                                       "body.name", // The default language is missing.
		replace(`"Tudástár"`, `" "`):                                                                          "body.name",
		replace(`"Tudástár"`, `"a\nb"`):                                                                       "body.name",
		replace(`"Tudástár"`, `"a\u0000b"`):                                                                   "body.name",
		replace(`"en":"Wiki"`, `"e|":"W"`):                                                                    "body.name",
		replace(`"Tudástár"`, `"`+strings.Repeat("á", 101)+`"`):                                               "body.name",
		replace(`"Amit tudunk"`, `"`+strings.Repeat("á", 1001)+`"`):                                           "body.description",
		replace(`"hu":"Amit tudunk"`, `"en":"What we know"`):                                                  "body.description",
		replace(`"https://wiki.test/"`, `"http://wiki.test/"`):                                                "body.url",
		replace(`"https://wiki.test/"`, `"javascript:alert(1)"`):                                              "body.url",
		replace(`"https://wiki.test/"`, `"/wiki"`):                                                            "body.url",
		replace(callback, `*`):                                                                                "body.redirectUris[0]",
		replace(callback, `https://wiki.test/*`):                                                              "body.redirectUris[0]",
		replace(callback, `https://wiki.test/#x`):                                                             "body.redirectUris[0]",
		replace(callback, `http://wiki.test/callback`):                                                        "body.redirectUris[0]",
		replace(callback, `http://localhost.evil.test/`):                                                      "body.redirectUris[0]",
		replace(callback, `https://wiki.test@evil.test/`):                                                     "body.redirectUris[0]",
		replace(callback, `https://wiki.test\\@evil.test/`):                                                   "body.redirectUris[0]",
		replace(callback, `https:///callback`):                                                                "body.redirectUris[0]",
		replace(callback, `https://wiki.test/{id}`):                                                           "body.redirectUris[0]",
		replace(callback, `https://wiki.test/?a=%zz`):                                                         "body.redirectUris[0]",
		replace(callback, `https://wiki.test/a|b`):                                                            "body.redirectUris[0]",
		replace(callback, `https://wiki.test:99999/`):                                                         "body.redirectUris[0]",
		replace(callback, `https://wiki.test/`+strings.Repeat("a", 238)):                                      "body.redirectUris[0]",
		replace(`"https://wiki.test/"`, `"https://wiki.test/`+strings.Repeat("a", 238)+`"`):                   "body.url",
		replace(callback, `/callback`):                                                                        "body.redirectUris[0]",
		replace(callback, ``):                                                                                 "body.redirectUris[0]",
		replace(callback, callback+`","`+callback):                                                            "body.redirectUris",
		replace(`["`+callback+`"]`, `[]`):                                                                     "body.redirectUris",
		replace(`"url"`, `"logoutUrl":"http://wiki.test/ended","url"`):                                        "body.logoutUrl",
		replace(`"url"`, `"logoutUrl":"/ended","url"`):                                                        "body.logoutUrl",
		replace(`"url"`, `"logoutUrl":"http://localhost:8080/ended","url"`):                                   "body.logoutUrl",
		replace(`"url"`, `"logoutUrl":"https://127.0.0.1/ended","url"`):                                       "body.logoutUrl",
		replace(`"url"`, `"connection":"saml","entityId":"wiki","logoutUrl":"https://wiki.test/ended","url"`): "body.logoutUrl",
		replace(`"editor"`, `"a:b"`):                                                                          "body.roles[1].key",
		replace(`"editor"`, `"Viewer"`):                                                                       "body.roles[1].key",
		replace(`"Olvasó"`, `""`):                                                                             "body.roles[0].name",
		replace(`"url"`, `"signatureAlgorithm":"none","url"`):                                                 "body.signatureAlgorithm",
		replace(`"url"`, `"ownerId":"`+strings.Repeat("a", 8)+`-0000-7000-8000-000000000000","url"`):          "body.ownerId",
		wiki[:strings.Index(wiki, `"roles"`)] + `"roles":[]}`:                                                 "body.roles",
	} {
		problem := wantProblem(t, p.send(http.MethodPost, "/applications", body, "Content-Type", "application/json"), 422, codeInvalid)
		if len(problem.Errors) != 1 || problem.Errors[0].Location != location {
			t.Errorf("%s: %+v, want %s", body, problem.Errors, location)
		}
	}
	// The engine and the portal need these names.
	for _, key := range []string{"account", "realm-management", "gopura", "gopura-portal", "gopura-service", "gopura-other"} {
		wantProblem(t, p.send(http.MethodPost, "/applications", replace(`"wiki"`, `"`+key+`"`), "Content-Type", "application/json"), 409, codeKeyTaken)
	}
	if all := p.applications(); len(all) != 0 {
		t.Errorf("applications = %+v, want none", all)
	}
	// On the own computer nothing is encrypted.
	p.add(replace(callback, `http://localhost:8080/callback`))
	if told := p.add(strings.Replace(replace(`"url"`, `"logoutUrl":"https://wiki.test/ended","url"`), `"wiki"`, `"told"`, 1)); told.LogoutURL != "https://wiki.test/ended" {
		t.Errorf("the address for ended sessions is %q", told.LogoutURL)
	}
	p.add(strings.Replace(replace(callback, `https://wiki.test/`+strings.Repeat("a", 237)), `"wiki"`, `"long"`, 1))
	p.add(strings.Replace(replace(callback, `https://wiki.test:8443/a%20b?c=(d)`), `"wiki"`, `"signs"`, 1))
}

// changeApplication sends a request that changes an application, and returns how it is afterwards.
func (p *portal) changeApplication(method, path, body string, status int) ApplicationDetails {
	p.Helper()
	response := p.send(method, "/applications/"+path, body, "Content-Type", "application/json")
	var changed ApplicationDetails
	if err := json.Unmarshal(response.Body.Bytes(), &changed); err != nil || response.Code != status {
		p.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body)
	}
	return changed
}

// seen puts the version of an application into a request.
func seen(body string, application ApplicationDetails) string {
	return strings.Replace(body, "2026-12-30T09:30:00Z", application.Version.Format(time.RFC3339Nano), 1)
}

func TestChangeAnApplication(t *testing.T) {
	p := administered(t)
	added := p.add(wiki)
	changed := p.changeApplication(http.MethodPut, added.ID, seen(wikiChange, added), 200)
	if changed.Key != "wiki" || changed.Name["hu"] != "Kézikönyv" || len(changed.Name) != 1 || len(changed.Description) != 0 || changed.URL != "https://book.test/" ||
		!slices.Equal(changed.RedirectURIs, []string{"https://book.test/in"}) || changed.PKCE || changed.SignatureAlgorithm != "RS256" || len(changed.Roles) != 2 {
		t.Errorf("application = %+v", changed)
	}
	// Somebody else has the earlier version on the screen.
	path := "/applications/" + added.ID
	wantProblem(t, p.send(http.MethodPut, path, seen(wikiChange, added), "Content-Type", "application/json"), 409, codeApplicationChanged)
	for body, location := range map[string]string{
		strings.Replace(wikiChange, "https://book.test/in", "https://*", 1):                               "body.redirectUris[0]",
		strings.Replace(wikiChange, `"https://book.test/"`, `"javascript:alert(1)"`, 1):                   "body.url",
		strings.Replace(wikiChange, `"hu"`, `"en"`, 1):                                                    "body.name",
		strings.Replace(wikiChange, `"url"`, `"key":"other","url"`, 1):                                    "body.key",
		strings.Replace(wikiChange, `"url"`, `"ownerId":"0194d3a0-0000-7000-8000-000000000000","url"`, 1): "body.ownerId",
	} {
		problem := wantProblem(t, p.send(http.MethodPut, path, seen(body, changed), "Content-Type", "application/json"), 422, codeInvalid)
		if len(problem.Errors) != 1 || problem.Errors[0].Location != location {
			t.Errorf("%s: %+v, want %s", body, problem.Errors, location)
		}
	}

	retired := p.changeApplication(http.MethodPut, added.ID+"/active", `{"active":false}`, 200)
	if retired.Status != "retired" || len(p.applications()) != 1 {
		t.Errorf("application = %+v", retired)
	}
	if back := p.changeApplication(http.MethodPut, added.ID+"/active", `{"active":true}`, 200); back.Status != "active" {
		t.Errorf("application = %+v", back)
	}
}

func TestChangeTheRolesOfAnApplication(t *testing.T) {
	p := administered(t)
	added := p.add(wiki)
	roles := "/applications/" + added.ID + "/roles"
	wantProblem(t, p.send(http.MethodPost, roles, `{"key":"VIEWER","name":{"hu":"x"},`+decided+`}`, "Content-Type", "application/json"), 409, codeKeyTaken)
	boss := `{"key":"boss","name":{"hu":"x"},` + decided + `}`
	for change, location := range map[[2]string]string{
		{`"boss"`, `"a:b"`}:                         "body.key",
		{`"hu":"x"`, `"en":"x"`}:                    "body.name",
		{`"key"`, `"description":{"en":"x"},"key"`}: "body.description",
		{`"key"`, `"maxDays":0,"key"`}:              "body.maxDays",
		{`"key"`, `"maxDays":3651,"key"`}:           "body.maxDays",
		{`"key"`, `"maxDays":1.5,"key"`}:            "body.maxDays",
		{`"manager"`, `"anybody"`}:                  "body.approvers[0].kind",
		{`"manager"`, `"person"`}:                   "body.approvers[0].personId",
		{`"manager"`, `"manager","personId":"0194d3a0-0000-7000-8000-000000000000"`}: "body.approvers[0].personId",
		{`"manager"`, `"person","personId":"0194d3a0-0000-7000-8000-000000000000"`}:  "body.approvers[0].personId",
		{`"requestable":true,`, ""}:               "body",
		{`"critical":false,`, ""}:                 "body",
		{`,"approvers":[{"kind":"manager"}]`, ""}: "body",
		{`[{"kind":"manager"}]`, `[]`}:            "body.approvers",
		{`[{"kind":"manager"}]`, `[` + strings.Repeat(`{"kind":"manager"},`, 5) + `{"kind":"manager"}]`}: "body.approvers",
	} {
		body := strings.Replace(boss, change[0], change[1], 1)
		problem := wantProblem(t, p.send(http.MethodPost, roles, body, "Content-Type", "application/json"), 422, codeInvalid)
		if len(problem.Errors) != 1 || problem.Errors[0].Location != location {
			t.Errorf("%s: %+v, want %s", body, problem.Errors, location)
		}
	}
	more := p.changeApplication(http.MethodPost, added.ID+"/roles", `{"key":"boss","name":{"hu":"Főnök"},`+decided+`}`, 201)
	if len(more.Roles) != 3 || more.Roles[2].Key != "boss" || more.Roles[2].Name["hu"] != "Főnök" {
		t.Errorf("roles = %+v", more.Roles)
	}
	path := added.ID + "/roles/" + added.Roles[0].ID
	wantProblem(t, p.send(http.MethodPut, "/applications/"+path, seen(roleTexts, added), "Content-Type", "application/json"), 409, codeApplicationChanged)
	wantProblem(t, p.send(http.MethodPut, "/applications/"+path, strings.Replace(roleTexts, "Vendég", " ", 1), "Content-Type", "application/json"), 422, codeInvalid)
	edited := p.changeApplication(http.MethodPut, path, seen(roleTexts, more), 200)
	if edited.Roles[0].Name["hu"] != "Vendég" || edited.Roles[0].Key != "viewer" {
		t.Errorf("roles = %+v", edited.Roles)
	}
	me := p.list("").People[0].ID
	latest := p.changeApplication(http.MethodPut, path, seen(strings.Replace(roleTexts, decided,
		`"requestable":false,"critical":false,"maxDays":30,"approvers":[{"kind":"application_owner"},{"kind":"person","personId":"`+me+`"}]`, 1), edited), 200)
	if r := latest.Roles[0]; r.Requestable || r.MaxDays == nil || *r.MaxDays != 30 || len(r.Approvers) != 2 || r.Approvers[0].Kind != "application_owner" || r.Approvers[1].Kind != "person" || r.Approvers[1].Person == nil || r.Approvers[1].Person.ID != me {
		t.Errorf("role = %+v", r)
	}
	if r := latest.Roles[1]; !r.Requestable || r.MaxDays != nil || len(r.Approvers) != 1 || r.Approvers[0].Kind != "manager" || r.Approvers[0].Person != nil {
		t.Errorf("another role = %+v", r)
	}
}

func TestANewApplicationNamesTheRoleWithoutAnApprover(t *testing.T) {
	p := administered(t)
	chosen := func(id string) string {
		return `"requestable":true,"critical":false,"approvers":[{"kind":"manager"},{"kind":"person","personId":"` + id + `"}]`
	}
	body := strings.Replace(wiki, decided, chosen(p.list("").People[0].ID), 1)
	body = strings.Replace(body, decided, chosen("0194d3a0-0000-7000-8000-000000000000"), 1)
	response := p.send(http.MethodPost, "/applications", body, "Content-Type", "application/json")
	var problem Problem
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if response.Code != 422 || len(problem.Errors) != 1 || problem.Errors[0].Location != "body.roles[1].approvers[1].personId" {
		t.Errorf("answer = %d %s, want only the second role", response.Code, response.Body)
	}
	if left := p.applications(); len(left) != 0 {
		t.Errorf("applications = %+v", left)
	}
}

func TestTheClientSecret(t *testing.T) {
	p := administered(t)
	path := "/applications/" + p.add(wiki).ID
	secret := func(path string) string {
		t.Helper()
		response := p.send(http.MethodPost, path, "")
		var shown ClientSecret
		if err := json.Unmarshal(response.Body.Bytes(), &shown); err != nil || response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", path, response.Code, response.Body)
		}
		return shown.ClientSecret
	}
	if first, second, again := secret(path+"/client-secret"), secret(path+"/client-secret/renewal"), secret(path+"/client-secret"); first != "hush-0" || second != "hush-1" || again != second {
		t.Errorf("secrets = %s, %s, %s", first, second, again)
	}
	if response := p.send(http.MethodGet, path, ""); strings.Contains(response.Body.String(), "hush") {
		t.Error("the application shows its secret to everybody who looks at it")
	}
	// The browser is gone, but the log has the entry already.
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	applications := NewApplications(slog.New(slog.DiscardHandler), p.store, p.secrets, "hu", time.UTC)
	person := p.list("").People[0].ID
	if out, err := applications.clientSecret(gone, strings.TrimPrefix(path, "/applications/"), true, person); err != nil || out.Body.ClientSecret != "hush-2" {
		t.Errorf("without the browser: %v", err)
	}
	p.secrets.err = keycloak.ErrNotSetUp
	wantProblem(t, p.send(http.MethodPost, path+"/client-secret", ""), 409, codeNotReady)
	p.secrets.err = errors.New("down")
	wantProblem(t, p.send(http.MethodPost, path+"/client-secret/renewal", ""), 503, codeEngineMissing)
	// The new secret may be there although the answer got lost, so nothing happens without an entry.
	p.secrets.err = nil
	calls := p.secrets.calls
	p.execute("revoke insert on audit_event from gopura_app")
	wantProblem(t, p.send(http.MethodPost, path+"/client-secret/renewal", ""), 500, codeServerFailed)
	if p.secrets.calls != calls {
		t.Error("the engine made a new secret without an entry in the log")
	}
	if strings.Contains(p.log.String(), "hush") || !strings.Contains(p.log.String(), "down") {
		t.Errorf("the log has the secret, or not the reason: %s", &p.log)
	}
}

const samlWiki = `{"key":"wiki","connection":"saml","entityId":"https://wiki.test/metadata","name":{"hu":"Tudástár"},"url":"https://wiki.test/",` +
	`"redirectUris":["https://wiki.test/saml"],"roles":[{"key":"viewer","name":{"hu":"Olvasó"},` + decided + `}]}`

func TestAnApplicationWithSAML(t *testing.T) {
	p := administered(t)
	json := []string{"Content-Type", "application/json"}
	replace := func(old, changed string) string { return strings.Replace(samlWiki, old, changed, 1) }
	const name = `"entityId":"https://wiki.test/metadata",`
	for body, location := range map[string]string{
		replace(name, ``):                                                    "body.entityId",
		replace(name, `"entityId":"",`):                                      "body.entityId",
		replace(name, `"entityId":"a b",`):                                   "body.entityId",
		replace(name, `"entityId":"tudástár",`):                              "body.entityId",
		replace(name, `"entityId":"`+strings.Repeat("a", 256)+`",`):          "body.entityId",
		replace(`"saml"`, `"oidc"`):                                          "body.entityId",
		replace(`["https://wiki.test/saml"]`, `[]`):                          "body.redirectUris",
		replace(`https://wiki.test/saml`, `https://wiki.test/*`):             "body.redirectUris[0]",
		strings.Replace(archive, `"redirectUris"`, name+`"redirectUris"`, 1): "body.entityId",
	} {
		problem := wantProblem(t, p.send(http.MethodPost, "/applications", body, json...), 422, codeInvalid)
		if len(problem.Errors) != 1 || problem.Errors[0].Location != location {
			t.Errorf("%s: %+v, want %s", body, problem.Errors, location)
		}
	}
	for _, reserved := range []string{"account", "gopura-portal"} {
		wantProblem(t, p.send(http.MethodPost, "/applications", replace(name, `"entityId":"`+reserved+`",`), json...), 409, codeEntityIDTaken)
	}
	added := p.add(samlWiki)
	if added.Connection != "saml" || added.EntityID != "https://wiki.test/metadata" || added.Ready {
		t.Errorf("application = %+v", added)
	}
	wantProblem(t, p.send(http.MethodPost, "/applications", replace(`"wiki"`, `"other"`), json...), 409, codeEntityIDTaken)
	wantProblem(t, p.send(http.MethodPost, "/applications/"+added.ID+"/client-secret", ""), 404, codeNotFound)

	change := func(entityID string) string {
		return `{"entityId":"` + entityID + `","name":{"hu":"Tudástár"},"url":"https://wiki.test/","redirectUris":["https://wiki.test/saml"],"version":"` +
			added.Version.Format(time.RFC3339Nano) + `"}`
	}
	wantProblem(t, p.send(http.MethodPut, "/applications/"+added.ID, change("account"), json...), 409, codeEntityIDTaken)
	wantProblem(t, p.send(http.MethodPut, "/applications/"+added.ID, strings.Replace(change("x"), `"entityId":"x",`, "", 1), json...), 422, codeInvalid)
	if changed := p.changeApplication(http.MethodPut, added.ID, change("wiki-by-name"), 200); changed.EntityID != "wiki-by-name" {
		t.Errorf("entity ID = %q", changed.EntityID)
	}
	// Without SAML there is none.
	other := p.add(strings.NewReplacer(name, ``, `"saml"`, `"oidc"`, `"key":"wiki"`, `"key":"shop"`).Replace(samlWiki))
	wantProblem(t, p.send(http.MethodPut, "/applications/"+other.ID, strings.Replace(change("x"), added.Version.Format(time.RFC3339Nano), other.Version.Format(time.RFC3339Nano), 1), json...), 422, codeInvalid)
}

func TestTheCertificateForSAML(t *testing.T) {
	p := administered(t)
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	until := time.Date(2037, 1, 2, 0, 0, 0, 0, time.UTC)
	template := x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: until}
	der, err := x509.CreateCertificate(nil, &template, &template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	p.secrets.certificate = base64.StdEncoding.EncodeToString(der)
	got := answered[SAMLCertificate](p, http.MethodGet, "/saml-certificate", "", 200)
	if block, _ := pem.Decode([]byte(got.Certificate)); block == nil || block.Type != "CERTIFICATE" || !bytes.Equal(block.Bytes, der) || !got.ValidUntil.Equal(until) {
		t.Errorf("certificate = %+v", got)
	}
	p.secrets.err = errors.New("down")
	wantProblem(t, p.send(http.MethodGet, "/saml-certificate", ""), 503, codeEngineMissing)
	p.execute("update portal_role set ended_at = now() where ended_at is null")
	wantProblem(t, p.send(http.MethodGet, "/saml-certificate", ""), 403, codeNotAllowed)
}
