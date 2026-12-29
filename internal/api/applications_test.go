package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const wiki = `{"key":"wiki","name":{"hu":"Tudástár","en":"Wiki"},"description":{"hu":"Amit tudunk"},"url":"https://wiki.test/",` +
	`"redirectUris":["https://wiki.test/callback"],"roles":[{"key":"viewer","name":{"hu":"Olvasó"}},{"key":"editor","name":{"hu":"Szerkesztő"}}]}`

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
	}
	for _, r := range requests {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 401, codeSessionMissing)
	}
	p.signIn()
	for _, r := range requests {
		wantProblem(t, p.send(r[0], r[1], r[2], "Content-Type", "application/json"), 403, codeNotAllowed)
	}
	p.execute("insert into portal_role (person_id, role) select id, 'administrator' from person")
	if all := p.applications(); len(all) != 0 {
		t.Errorf("somebody without the role added %+v", all)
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

func TestApplicationsThatCannotBe(t *testing.T) {
	p := administered(t)
	const callback = `https://wiki.test/callback`
	replace := func(old, changed string) string { return strings.Replace(wiki, old, changed, 1) }
	for body, location := range map[string]string{
		replace(`"wiki"`, `"Wiki"`):                                                                  "body.key",
		replace(`"wiki"`, `"w"`):                                                                     "body.key",
		replace(`"wiki"`, `"wi:ki"`):                                                                 "body.key",
		replace(`"wiki"`, `"wiki-"`):                                                                 "body.key",
		replace(`"hu":"Tudástár",`, ``):                                                              "body.name", // The default language is missing.
		replace(`"Tudástár"`, `" "`):                                                                 "body.name",
		replace(`"Tudástár"`, `"a\nb"`):                                                              "body.name",
		replace(`"Tudástár"`, `"a\u0000b"`):                                                          "body.name",
		replace(`"en":"Wiki"`, `"e|":"W"`):                                                           "body.name",
		replace(`"Tudástár"`, `"`+strings.Repeat("á", 101)+`"`):                                      "body.name",
		replace(`"Amit tudunk"`, `"`+strings.Repeat("á", 1001)+`"`):                                  "body.description",
		replace(`"hu":"Amit tudunk"`, `"en":"What we know"`):                                         "body.description",
		replace(`"https://wiki.test/"`, `"http://wiki.test/"`):                                       "body.url",
		replace(`"https://wiki.test/"`, `"javascript:alert(1)"`):                                     "body.url",
		replace(`"https://wiki.test/"`, `"/wiki"`):                                                   "body.url",
		replace(callback, `*`):                                                                       "body.redirectUris[0]",
		replace(callback, `https://wiki.test/*`):                                                     "body.redirectUris[0]",
		replace(callback, `https://wiki.test/#x`):                                                    "body.redirectUris[0]",
		replace(callback, `http://wiki.test/callback`):                                               "body.redirectUris[0]",
		replace(callback, `http://localhost.evil.test/`):                                             "body.redirectUris[0]",
		replace(callback, `https://wiki.test@evil.test/`):                                            "body.redirectUris[0]",
		replace(callback, `https://wiki.test\\@evil.test/`):                                          "body.redirectUris[0]",
		replace(callback, `https:///callback`):                                                       "body.redirectUris[0]",
		replace(callback, `https://wiki.test/{id}`):                                                  "body.redirectUris[0]",
		replace(callback, `https://wiki.test/?a=%zz`):                                                "body.redirectUris[0]",
		replace(callback, `https://wiki.test/a|b`):                                                   "body.redirectUris[0]",
		replace(callback, `https://wiki.test:99999/`):                                                "body.redirectUris[0]",
		replace(callback, `https://wiki.test/`+strings.Repeat("a", 238)):                             "body.redirectUris[0]",
		replace(`"https://wiki.test/"`, `"https://wiki.test/`+strings.Repeat("a", 238)+`"`):          "body.url",
		replace(callback, `/callback`):                                                               "body.redirectUris[0]",
		replace(callback, ``):                                                                        "body.redirectUris[0]",
		replace(callback, callback+`","`+callback):                                                   "body.redirectUris",
		replace(`["`+callback+`"]`, `[]`):                                                            "body.redirectUris",
		replace(`"editor"`, `"a:b"`):                                                                 "body.roles[1].key",
		replace(`"editor"`, `"Viewer"`):                                                              "body.roles[1].key",
		replace(`"Olvasó"`, `""`):                                                                    "body.roles[0].name",
		replace(`"url"`, `"signatureAlgorithm":"none","url"`):                                        "body.signatureAlgorithm",
		replace(`"url"`, `"ownerId":"`+strings.Repeat("a", 8)+`-0000-7000-8000-000000000000","url"`): "body.ownerId",
		wiki[:strings.Index(wiki, `"roles"`)] + `"roles":[]}`:                                        "body.roles",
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
	p.add(strings.Replace(replace(callback, `https://wiki.test/`+strings.Repeat("a", 237)), `"wiki"`, `"long"`, 1))
	p.add(strings.Replace(replace(callback, `https://wiki.test:8443/a%20b?c=(d)`), `"wiki"`, `"signs"`, 1))
}
