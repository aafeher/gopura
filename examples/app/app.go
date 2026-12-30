package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Browsers accept cookies with this prefix only from the application itself, and only over HTTPS or from localhost.
const (
	sessionCookie = "__Host-example-session"
	attemptCookie = "__Host-example-attempt"
)

// attemptLifetime is how long somebody can take for the sign-in.
const attemptLifetime = time.Hour

//go:embed page.html style.css
var files embed.FS

var page = template.Must(template.ParseFS(files, "page.html"))

// session is somebody who is signed in and has a role here. The browser knows only its ID.
type session struct {
	Name, Username string
	Roles          []string
	until          time.Time
}

type app struct {
	cfg      config
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	// signOutURL is where the session in the sign-in engine ends.
	signOutURL string
	client     *http.Client
	now        func() time.Time

	mu       sync.Mutex
	sessions map[string]session
}

// newApp asks the sign-in engine for its addresses and keys.
func newApp(ctx context.Context, cfg config) (*app, error) {
	a := &app{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}, now: time.Now, sessions: map[string]session{}}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, a.client), cfg.issuer)
	if err != nil {
		return nil, fmt.Errorf("ask the sign-in engine: %w", err)
	}
	var more struct {
		SignOut string `json:"end_session_endpoint"`
	}
	if err := provider.Claims(&more); err != nil {
		return nil, fmt.Errorf("read the answer of the sign-in engine: %w", err)
	}
	if more.SignOut == "" {
		return nil, errors.New("the sign-in engine has no address for signing out")
	}
	a.signOutURL = more.SignOut
	// The token must be for this application, and signed the way that Gopura shows.
	a.verifier = provider.Verifier(&oidc.Config{ClientID: cfg.clientID, SupportedSigningAlgs: []string{oidc.ES256}, Now: func() time.Time { return a.now() }})
	endpoint := provider.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	a.oauth = oauth2.Config{
		ClientID: cfg.clientID, ClientSecret: cfg.secret, Endpoint: endpoint, RedirectURL: cfg.url + "/callback",
		Scopes: []string{oidc.ScopeOpenID, "profile", "email"},
	}
	return a, nil
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.home)
	mux.HandleFunc("GET /callback", a.callback)
	mux.HandleFunc("GET /no-access", func(w http.ResponseWriter, _ *http.Request) {
		a.show(w, http.StatusForbidden, "no-access", nil)
	})
	mux.HandleFunc("POST /sign-out", a.signOut)
	mux.Handle("GET /style.css", http.FileServerFS(files))
	// No other site can sign somebody out.
	protected := http.NewCrossOriginProtection().Handler(mux)
	engine, _ := url.Parse(a.signOutURL)
	policy := "default-src 'none'; style-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self' " + engine.Scheme + "://" + engine.Host
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		protected.ServeHTTP(w, r)
	})
}

// home is the only page of this application. Every further one must begin in the same way.
func (a *app) home(w http.ResponseWriter, r *http.Request) {
	person, ok := a.signedIn(r)
	if !ok {
		a.signIn(w, r)
		return
	}
	a.show(w, http.StatusOK, "home", person)
}

// signedIn returns who sends the request. Everybody in a session has at least one role: see callback.
func (a *app) signedIn(r *http.Request) (session, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return session{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	person, ok := a.sessions[cookie.Value]
	return person, ok && a.now().Before(person.until)
}

// signIn leads to the sign-in page. Whoever is signed in there already comes back at once, with the roles of this moment.
func (a *app) signIn(w http.ResponseWriter, r *http.Request) {
	state, nonce, verifier := rand.Text(), rand.Text(), oauth2.GenerateVerifier()
	// Only the browser that began the sign-in can finish it.
	setCookie(w, attemptCookie, strings.Join([]string{state, nonce, verifier}, "."), attemptLifetime)
	http.Redirect(w, r, a.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusSeeOther)
}

// callback is where the sign-in engine sends people back.
func (a *app) callback(w http.ResponseWriter, r *http.Request) {
	person, err := a.finish(r)
	if errors.Is(err, errOtherAttempt) {
		// Another tab was faster. If it is done, this one is signed in too. Otherwise it begins again, and its cookie stays.
		// Without any cookie that would never end, because the browser may refuse them.
		_, signedIn := a.signedIn(r)
		_, noCookie := r.Cookie(attemptCookie)
		if signedIn || noCookie == nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	setCookie(w, attemptCookie, "", -1)
	if err != nil {
		slog.Warn("a sign-in failed", "error", err)
		a.show(w, http.StatusBadRequest, "failed", nil)
		return
	}
	// Whatever was before, it ends here.
	a.end(w, r)
	// The sign-in engine lets everybody in who has an account. That they may enter this application, only their role says.
	if len(person.Roles) == 0 {
		http.Redirect(w, r, "/no-access", http.StatusSeeOther)
		return
	}
	id := rand.Text()
	person.until = a.now().Add(a.cfg.session)
	a.mu.Lock()
	maps.DeleteFunc(a.sessions, func(_ string, old session) bool { return !a.now().Before(old.until) })
	a.sessions[id] = person
	a.mu.Unlock()
	setCookie(w, sessionCookie, id, a.cfg.session)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// errOtherAttempt means that this browser does not wait for this answer.
var errOtherAttempt = errors.New("the answer belongs to no sign-in that this browser has open")

// finish turns the answer of the sign-in engine into a person.
func (a *app) finish(r *http.Request) (session, error) {
	cookie, err := r.Cookie(attemptCookie)
	if err != nil {
		return session{}, errOtherAttempt
	}
	attempt := strings.Split(cookie.Value, ".")
	query := r.URL.Query()
	if len(attempt) != 3 || !same(attempt[0], query.Get("state")) {
		return session{}, errOtherAttempt
	}
	if issuer := query.Get("iss"); issuer != a.cfg.issuer {
		return session{}, fmt.Errorf("the answer comes from %.100q", issuer)
	}
	if reason := query.Get("error"); reason != "" {
		return session{}, fmt.Errorf("the sign-in engine answers %.100q", reason)
	}
	ctx := oidc.ClientContext(r.Context(), a.client)
	tokens, err := a.oauth.Exchange(ctx, query.Get("code"), oauth2.VerifierOption(attempt[2]))
	if refused, ok := errors.AsType[*oauth2.RetrieveError](err); ok {
		// The whole answer does not belong into the log: it can be a long page of a proxy.
		return session{}, fmt.Errorf("get the token: status %d, %.100q", refused.Response.StatusCode, refused.ErrorCode)
	}
	if err != nil {
		return session{}, fmt.Errorf("get the token: %w", err)
	}
	raw, _ := tokens.Extra("id_token").(string)
	token, err := a.verifier.Verify(ctx, raw)
	if err != nil {
		return session{}, fmt.Errorf("check the token: %w", err)
	}
	if !same(attempt[1], token.Nonce) {
		return session{}, errors.New("the token belongs to another sign-in")
	}
	// The claim is missing if the person has no role here.
	var claims struct {
		Name     string   `json:"name"`
		Username string   `json:"preferred_username"`
		Roles    []string `json:"roles"`
	}
	if err := token.Claims(&claims); err != nil {
		return session{}, fmt.Errorf("read the token: %w", err)
	}
	return session{Name: claims.Name, Username: claims.Username, Roles: claims.Roles}, nil
}

// signOut ends the session here, and leads to where the one in the sign-in engine ends. Otherwise the next click would sign
// the person in again. That page asks first, because the browser brings no token: none ever leaves this program.
func (a *app) signOut(w http.ResponseWriter, r *http.Request) {
	a.end(w, r)
	http.Redirect(w, r, a.signOutURL+"?"+url.Values{"client_id": {a.cfg.clientID}}.Encode(), http.StatusSeeOther)
}

// end forgets the session of the browser.
func (a *app) end(w http.ResponseWriter, r *http.Request) {
	setCookie(w, sessionCookie, "", -1)
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, cookie.Value)
}

func (a *app) show(w http.ResponseWriter, status int, name string, content any) {
	var body bytes.Buffer
	if err := page.ExecuteTemplate(&body, name, content); err != nil {
		slog.Error("show a page", "error", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}

func same(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// setCookie keeps a value in the browser, out of reach of scripts. A negative time deletes it.
func setCookie(w http.ResponseWriter, name, value string, lifetime time.Duration) {
	age := int(lifetime.Seconds())
	if lifetime < 0 {
		age = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: age, Secure: true, HttpOnly: true,
		// The answer of the sign-in engine comes from another site, so "Strict" would lose the cookie.
		SameSite: http.SameSiteLaxMode,
	})
}
