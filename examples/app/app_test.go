package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
)

// engine answers in the place of the sign-in engine. The browser tests use the real one.
type engine struct {
	*httptest.Server
	key    *ecdsa.PrivateKey
	weak   *rsa.PrivateKey
	claims map[string]any
	// sign makes the token. Without it, it is signed as it must be.
	sign      func(claims string) string
	challenge string
	// page is what a proxy answers in the place of the engine.
	page string
	// asked counts the questions for a token.
	asked int
}

func newEngine(t *testing.T) *engine {
	t.Helper()
	e := &engine{}
	var err error
	if e.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		t.Fatal(err)
	}
	if e.weak, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
		t.Fatal(err)
	}
	library := &oidctest.Server{PublicKeys: []oidctest.PublicKey{
		{PublicKey: e.key.Public(), KeyID: "right", Algorithm: oidc.ES256}, {PublicKey: e.weak.Public(), KeyID: "weak", Algorithm: oidc.RS256},
	}}
	mux := http.NewServeMux()
	mux.Handle("/keys", library)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": e.URL, "authorization_endpoint": e.URL + "/auth", "token_endpoint": e.URL + "/token", "jwks_uri": e.URL + "/keys",
			"end_session_endpoint": e.URL + "/end", "id_token_signing_alg_values_supported": []string{"ES256", "RS256"},
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		e.asked++
		if e.page != "" {
			http.Error(w, e.page, http.StatusBadGateway)
			return
		}
		id, secret, _ := r.BasicAuth()
		sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		if id != "wiki" || secret != "secret" || r.PostFormValue("code") != "code" ||
			base64.RawURLEncoding.EncodeToString(sum[:]) != e.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		content, _ := json.Marshal(e.claims)
		sign := e.sign
		if sign == nil {
			sign = func(claims string) string { return oidctest.SignIDToken(e.key, "right", oidc.ES256, claims) }
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "x", "token_type": "Bearer", "id_token": sign(string(content))})
	})
	e.Server = httptest.NewServer(mux)
	t.Cleanup(e.Close)
	return e
}

// browser keeps the cookies.
type browser struct {
	handler http.Handler
	cookies map[string]string
}

func (b *browser) send(method, path string) *http.Response { return b.sendFrom("none", method, path) }

// sendFrom sends a request that a page of this site begins, as browsers call it.
func (b *browser) sendFrom(site, method, path string) *http.Response {
	request := httptest.NewRequestWithContext(context.Background(), method, path, nil)
	request.Header.Set("Sec-Fetch-Site", site)
	for name, value := range b.cookies {
		request.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:gosec // A request carries only the name and the value.
	}
	recorder := httptest.NewRecorder()
	b.handler.ServeHTTP(recorder, request)
	response := recorder.Result()
	for _, cookie := range response.Cookies() {
		if cookie.MaxAge < 0 {
			delete(b.cookies, cookie.Name)
		} else {
			b.cookies[cookie.Name] = cookie.Value
		}
	}
	return response
}

func start(t *testing.T) (*engine, *app, *browser) {
	t.Helper()
	e := newEngine(t)
	a, err := newApp(t.Context(), config{issuer: e.URL, clientID: "wiki", secret: "secret", url: "https://app.test", session: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return e, a, &browser{a.handler(), map[string]string{}}
}

// begin opens the application, and returns the answer that the engine gives when Jane has signed in.
func (e *engine) begin(t *testing.T, b *browser, roles ...string) url.Values {
	t.Helper()
	response := b.send(http.MethodGet, "/")
	address, err := response.Location()
	if err != nil || !strings.HasPrefix(address.String(), e.URL+"/auth?") {
		t.Fatalf("opening the application: %d to %v, %v", response.StatusCode, address, err)
	}
	query := address.Query()
	if query.Get("redirect_uri") != "https://app.test/callback" || query.Get("code_challenge_method") != "S256" {
		t.Fatalf("the sign-in begins with %v", query)
	}
	e.challenge = query.Get("code_challenge")
	e.claims = map[string]any{
		"iss": e.URL, "aud": "wiki", "sub": "1", "exp": time.Now().Add(time.Hour).Unix(), "nonce": query.Get("nonce"),
		"name": "Jane <b>Doe</b>", "preferred_username": "jane",
	}
	if len(roles) > 0 {
		e.claims["roles"] = roles
	}
	return url.Values{"state": {query.Get("state")}, "iss": {e.URL}, "code": {"code"}}
}

func text(t *testing.T, response *http.Response) string {
	t.Helper()
	var content strings.Builder
	if err := response.Write(&content); err != nil {
		t.Fatal(err)
	}
	return content.String()
}

func TestNobodyGetsInWithoutARole(t *testing.T) {
	for name, roles := range map[string]any{"missing": nil, "empty": []string{}} {
		e, a, b := start(t)
		answer := e.begin(t, b)
		if roles != nil {
			e.claims["roles"] = roles
		}
		response := b.send(http.MethodGet, "/callback?"+answer.Encode())
		if response.Header.Get("Location") != "/no-access" || len(a.sessions) != 0 || len(b.cookies) != 0 {
			t.Errorf("%s: sent to %q with %d sessions and the cookies %v", name, response.Header.Get("Location"), len(a.sessions), b.cookies)
		}
		if response := b.send(http.MethodGet, "/no-access"); response.StatusCode != http.StatusForbidden {
			t.Errorf("%s: the page answers %d, want 403", name, response.StatusCode)
		}
		if response := b.send(http.MethodGet, "/"); response.StatusCode != http.StatusSeeOther {
			t.Errorf("%s: the application answers %d, want the way to the sign-in", name, response.StatusCode)
		}
	}
}

func TestOnlyTheRightAnswerSignsIn(t *testing.T) {
	for name, change := range map[string]func(e *engine, answer url.Values, b *browser){
		"another state":       func(_ *engine, answer url.Values, _ *browser) { answer.Set("state", "x") },
		"no state":            func(_ *engine, answer url.Values, b *browser) { answer.Del("state"); b.cookies[attemptCookie] = ".." },
		"another browser":     func(_ *engine, _ url.Values, b *browser) { clear(b.cookies) },
		"another issuer":      func(_ *engine, answer url.Values, _ *browser) { answer.Set("iss", "https://other.test") },
		"no issuer":           func(_ *engine, answer url.Values, _ *browser) { answer.Del("iss") },
		"an error":            func(_ *engine, answer url.Values, _ *browser) { answer.Set("error", "access_denied") },
		"another code":        func(_ *engine, answer url.Values, _ *browser) { answer.Set("code", "x") },
		"another verifier":    func(e *engine, _ url.Values, _ *browser) { e.challenge = "x" },
		"another application": func(e *engine, _ url.Values, _ *browser) { e.claims["aud"] = "shop" },
		"another nonce":       func(e *engine, _ url.Values, _ *browser) { e.claims["nonce"] = "x" },
		"an old token":        func(e *engine, _ url.Values, _ *browser) { e.claims["exp"] = time.Now().Add(-time.Hour).Unix() },
		"a weaker signature": func(e *engine, _ url.Values, _ *browser) {
			e.sign = func(claims string) string { return oidctest.SignIDToken(e.weak, "weak", oidc.RS256, claims) }
		},
		"no token": func(e *engine, _ url.Values, _ *browser) { e.sign = func(string) string { return "" } },
	} {
		e, a, b := start(t)
		answer := e.begin(t, b, "viewer")
		change(e, answer, b)
		response := b.send(http.MethodGet, "/callback?"+answer.Encode())
		// If the browser waits for another answer, it begins again.
		if strings.HasSuffix(name, " state") {
			if response.Header.Get("Location") != "/" || len(a.sessions) != 0 || b.cookies[sessionCookie] != "" || e.asked != 0 {
				t.Errorf("%s: sent to %q with %d sessions", name, response.Header.Get("Location"), len(a.sessions))
			}
			continue
		}
		if response.StatusCode != http.StatusBadRequest || len(a.sessions) != 0 || len(b.cookies) != 0 {
			t.Errorf("%s: %d with %d sessions and the cookies %v, want 400 and nothing", name, response.StatusCode, len(a.sessions), b.cookies)
		}
	}
}

func TestTwoTabsSignInTogether(t *testing.T) {
	e, a, b := start(t)
	first := e.begin(t, b, "viewer")
	second := e.begin(t, b, "viewer")
	// The answer for the first tab disturbs neither the second one nor itself.
	if response := b.send(http.MethodGet, "/callback?"+first.Encode()); response.Header.Get("Location") != "/" || len(a.sessions) != 0 {
		t.Errorf("the first tab: %d to %q", response.StatusCode, response.Header.Get("Location"))
	}
	for _, name := range []string{"the second tab", "the second tab, reloaded", "the first tab, later"} {
		answer := second
		if strings.HasPrefix(name, "the first") {
			answer = first
		}
		if response := b.send(http.MethodGet, "/callback?"+answer.Encode()); response.Header.Get("Location") != "/" || len(a.sessions) != 1 || e.asked != 1 {
			t.Errorf("%s: %d to %q, %d sessions, %d questions to the engine", name, response.StatusCode, response.Header.Get("Location"), len(a.sessions), e.asked)
		}
	}
	if response := b.send(http.MethodGet, "/"); response.StatusCode != http.StatusOK {
		t.Errorf("afterwards the page answers %d, want 200", response.StatusCode)
	}
}

func TestANewSignInEndsTheEarlierSession(t *testing.T) {
	for _, roles := range [][]string{nil, {"editor"}} {
		e, a, b := start(t)
		signIn(t, e, b, "viewer")
		earlier := b.cookies[sessionCookie]
		delete(b.cookies, sessionCookie)
		answer := e.begin(t, b, roles...)
		b.cookies[sessionCookie] = earlier
		b.send(http.MethodGet, "/callback?"+answer.Encode())
		if _, kept := a.sessions[earlier]; kept || len(a.sessions) != len(roles) || b.cookies[sessionCookie] == earlier {
			t.Errorf("with the roles %v the earlier session goes on", roles)
		}
	}
}

// Not in parallel with others: the log belongs to all of them.
func TestTheLogStaysShortAndWithoutSecrets(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	e, _, b := start(t)
	for _, change := range []func(url.Values){
		func(url.Values) { e.page = strings.Repeat("page ", 1000) },
		func(url.Values) { e.page, e.claims["nonce"] = "", "x" },
		func(answer url.Values) { answer.Set("iss", "x") },
	} {
		log.Reset()
		answer := e.begin(t, b, "viewer")
		change(answer)
		if response := b.send(http.MethodGet, "/callback?"+answer.Encode()); response.StatusCode != http.StatusBadRequest {
			t.Errorf("a failed sign-in answers %d, want 400", response.StatusCode)
		}
		if line := log.String(); line == "" || len(line) > 500 || strings.Contains(line, "page ") || strings.Contains(line, "eyJ") ||
			strings.Contains(line, answer.Get("state")) || strings.Contains(line, "secret") {
			t.Errorf("the log has %.600q", line)
		}
	}
}

func TestEveryAnswerHasTheHeaders(t *testing.T) {
	e, _, b := start(t)
	for _, path := range []string{"/", "/callback", "/no-access", "/style.css", "/nothing"} {
		header := b.send(http.MethodGet, path).Header
		for name, want := range map[string]string{
			"Content-Security-Policy": "default-src 'none'; style-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self' " + e.URL,
			"X-Content-Type-Options":  "nosniff", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store",
		} {
			if header.Get(name) != want {
				t.Errorf("%s has %s: %q, want %q", path, name, header.Get(name), want)
			}
		}
	}
}

func signIn(t *testing.T, e *engine, b *browser, roles ...string) {
	t.Helper()
	answer := e.begin(t, b, roles...)
	response := b.send(http.MethodGet, "/callback?"+answer.Encode())
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/" {
		t.Fatalf("the sign-in ends with %d to %q", response.StatusCode, response.Header.Get("Location"))
	}
	for _, cookie := range response.Cookies() {
		if !strings.HasPrefix(cookie.Name, "__Host-") || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" {
			t.Errorf("the cookie %s is open to others: %v", cookie.Name, cookie)
		}
	}
}

func TestThePageShowsTheRoles(t *testing.T) {
	e, _, b := start(t)
	signIn(t, e, b, "viewer", "editor")
	response := b.send(http.MethodGet, "/")
	content := text(t, response)
	for _, want := range []string{"<code>viewer</code>", "<code>editor</code>", "Jane &lt;b&gt;Doe&lt;/b&gt;"} {
		if !strings.Contains(content, want) {
			t.Errorf("the page has no %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "eyJ") {
		t.Error("the browser gets a token")
	}
}

func TestTheRolesAreAskedForAgainWhenTheSessionEnds(t *testing.T) {
	e, a, b := start(t)
	signIn(t, e, b, "viewer")
	earlier := maps.Clone(b.cookies)
	now := time.Now()
	a.now = func() time.Time { return now }
	now = now.Add(59 * time.Second)
	if response := b.send(http.MethodGet, "/"); response.StatusCode != http.StatusOK {
		t.Errorf("before the end: %d, want 200", response.StatusCode)
	}
	now = now.Add(2 * time.Second)
	if response := b.send(http.MethodGet, "/"); response.StatusCode != http.StatusSeeOther {
		t.Errorf("after the end: %d, want the way to the sign-in", response.StatusCode)
	}
	now = time.Now()
	signIn(t, e, &browser{b.handler, map[string]string{}}, "viewer")
	now = now.Add(2 * time.Minute)
	signIn(t, e, b, "editor")
	if len(a.sessions) != 1 {
		t.Errorf("%d sessions are kept, want only the one that is open", len(a.sessions))
	}
	b.cookies = earlier
	if response := b.send(http.MethodGet, "/"); response.StatusCode != http.StatusSeeOther {
		t.Errorf("with the earlier session: %d, want the way to the sign-in", response.StatusCode)
	}
}

func TestSigningOutEndsBothSessions(t *testing.T) {
	e, a, b := start(t)
	signIn(t, e, b, "viewer")
	if response := b.sendFrom("cross-site", http.MethodPost, "/sign-out"); response.StatusCode != http.StatusForbidden || len(a.sessions) != 1 {
		t.Errorf("another site signs out: %d, %d sessions left", response.StatusCode, len(a.sessions))
	}
	if response := b.send(http.MethodGet, "/sign-out"); response.StatusCode != http.StatusMethodNotAllowed || len(a.sessions) != 1 {
		t.Errorf("a link signs out: %d, %d sessions left", response.StatusCode, len(a.sessions))
	}
	response := b.sendFrom("same-origin", http.MethodPost, "/sign-out")
	address, err := response.Location()
	if err != nil || address.String() != e.URL+"/end?client_id=wiki" {
		t.Errorf("signing out leads to %v, %v", address, err)
	}
	if len(a.sessions) != 0 || len(b.cookies) != 0 {
		t.Errorf("after signing out there are %d sessions and the cookies %v", len(a.sessions), b.cookies)
	}
}

func TestSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	right := map[string]string{
		"APP_ISSUER": "https://gopura.test/realms/gopura", "APP_CLIENT_ID": "wiki", "APP_CLIENT_SECRET_FILE": file, "APP_URL": "https://app.test/",
	}
	read := func(name, value string) (config, error) {
		env := maps.Clone(right)
		env[name] = value
		return settings(func(name string) string { return env[name] })
	}
	cfg, err := read("APP_SESSION", "90s")
	want := config{right["APP_ISSUER"], "wiki", "secret", "https://app.test", "127.0.0.1:9000", 90 * time.Second}
	if err != nil || cfg != want {
		t.Errorf("settings() = %v, %v", cfg, err)
	}
	if cfg, err := read("APP_URL", "http://localhost:9000"); err != nil || cfg.session != 5*time.Minute {
		t.Errorf("on the own computer: %v, session %v", err, cfg.session)
	}
	for _, wrong := range [][2]string{
		{"APP_ISSUER", ""},
		{"APP_CLIENT_ID", ""},
		{"APP_CLIENT_SECRET_FILE", ""},
		{"APP_CLIENT_SECRET_FILE", file + "x"},
		{"APP_CLIENT_SECRET_FILE", os.DevNull},
		{"APP_URL", ""},
		{"APP_URL", "http://app.test"},
		{"APP_URL", "https://app.test/wiki"},
		{"APP_URL", "app.test"},
		{"APP_URL", "https://app.test?"},
		{"APP_URL", "https://app.test#"},
		{"APP_URL", "https://app.test?a=b"},
		{"APP_URL", "https://jane@app.test"},
		{"APP_SESSION", "0s"},
		{"APP_SESSION", "-5m"},
		{"APP_SESSION", "5"},
	} {
		if _, err := read(wrong[0], wrong[1]); err == nil || strings.Contains(err.Error(), "secret\n") {
			t.Errorf("%s=%q: %v", wrong[0], wrong[1], err)
		}
	}
}
