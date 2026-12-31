package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

// clock is a time that only the test moves.
type clock struct{ time.Time }

func (c *clock) now() time.Time { return c.Time }

// limited returns an API with one operation of each kind, and room for two requests at once and one more every minute.
func limited(t *testing.T, c *clock) (http.Handler, limits) {
	t.Helper()
	s := newServer(slog.New(slog.DiscardHandler), func(r *http.Request) (*session, error) {
		id := r.Header.Get("Session")
		if id == "" {
			return nil, nil
		}
		return &session{personID: "7", hash: store.TokenHash([]byte(id + "0123456789012345678901234567890")[:32])}, nil
	})
	for _, l := range []*limiter{s.limits.address, s.limits.session, s.limits.changes} {
		l.burst, l.pause, l.now = 2, time.Minute, c.now
	}
	answer := func(context.Context, *noInput) (*noOutput, error) { return nil, nil }
	register(s, operation{id: "open", method: http.MethodGet, path: "/open", permission: permissionPublic}, answer)
	register(s, operation{id: "page", method: http.MethodGet, path: "/page", permission: permissionPublic, page: true}, answer)
	register(s, operation{id: "read", method: http.MethodGet, path: "/read", permission: permissionSignedIn}, answer)
	register(s, operation{id: "change", method: http.MethodPost, path: "/change", permission: permissionSignedIn}, answer)
	return s.handler(), s.limits
}

func wantAllowed(t *testing.T, handler http.Handler, method, path string, header ...string) {
	t.Helper()
	if got := call(t, handler, method, "/api/v1"+path, "", header...); got.Code != http.StatusNoContent {
		t.Errorf("%s %s %v = %d %s, want an answer", method, path, header, got.Code, got.Body)
	}
}

func wantRefused(t *testing.T, handler http.Handler, wait, method, path string, header ...string) {
	t.Helper()
	got := call(t, handler, method, "/api/v1"+path, "", header...)
	wantProblem(t, got, http.StatusTooManyRequests, codeTooMany)
	if after := got.Header().Get("Retry-After"); after != wait {
		t.Errorf("Retry-After = %q, want %q", after, wait)
	}
}

func TestTooManyRequestsFromAnAddress(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	handler, _ := limited(t, c)
	const from = "X-Forwarded-For"
	wantAllowed(t, handler, http.MethodGet, "/open", from, "192.0.2.1")
	wantAllowed(t, handler, http.MethodGet, "/open", from, "192.0.2.1")
	wantRefused(t, handler, "60", http.MethodGet, "/open", from, "192.0.2.1")
	// The same address in another form.
	wantRefused(t, handler, "60", http.MethodGet, "/open", from, "::ffff:192.0.2.1")
	// Another address is not affected, and neither is somebody behind the same one who is signed in.
	wantAllowed(t, handler, http.MethodGet, "/open", from, "192.0.2.2")
	wantAllowed(t, handler, http.MethodGet, "/read", from, "192.0.2.1", "Session", "a")

	c.Time = c.Add(30 * time.Second)
	wantRefused(t, handler, "30", http.MethodGet, "/open", from, "192.0.2.1")
	c.Time = c.Add(30 * time.Second)
	wantAllowed(t, handler, http.MethodGet, "/open", from, "192.0.2.1")
	wantRefused(t, handler, "60", http.MethodGet, "/open", from, "192.0.2.1")
}

// Whoever has one address of IPv6 has the whole network.
func TestTooManyRequestsFromANetwork(t *testing.T) {
	handler, _ := limited(t, &clock{time.Unix(1000, 0)})
	wantAllowed(t, handler, http.MethodGet, "/open", "X-Forwarded-For", "2001:db8:0:1::1")
	wantAllowed(t, handler, http.MethodGet, "/open", "X-Forwarded-For", "2001:db8:0:1:ffff::2")
	wantRefused(t, handler, "60", http.MethodGet, "/open", "X-Forwarded-For", "2001:db8:0:1::3")
	wantAllowed(t, handler, http.MethodGet, "/open", "X-Forwarded-For", "2001:db8:0:2::1")
}

// The proxy names the visitor in every request. Without a name it comes from the sign-in engine, which can end many
// sessions at once.
func TestTheEngineIsNotLimited(t *testing.T) {
	handler, _ := limited(t, &clock{time.Unix(1000, 0)})
	for range 10 {
		wantAllowed(t, handler, http.MethodGet, "/open")
	}
}

// With the real addresses, because each of them has to say where it leads.
func TestTooManySignInsLeadToAPage(t *testing.T) {
	p := newPortal(t)
	s := newServer(slog.New(slog.DiscardHandler), nobody)
	s.sessions = p.sessions
	s.registerSignIn()
	s.limits.address.burst = 0
	remembered, err := p.sessions.remember(keycloak.Attempt{State: "right", Task: keycloak.TaskPassword}, "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, cookie, want string }{
		{"/sign-in", "", "/sign-in-failed?reason=busy"},
		{"/sign-in?task=password", "", "/settings?outcome=failed&task=password#security"},
		{"/sign-in/callback?state=right&code=code", "", "/sign-in-failed?reason=busy"},
		// The password is changed by now.
		{"/sign-in/callback?state=right&code=code", attemptCookie + "=" + remembered.Value, "/settings?outcome=unknown&task=password#security"},
	} {
		got := call(t, s.handler(), http.MethodGet, "/api/v1"+c.path, "", "X-Forwarded-For", "192.0.2.1", "Cookie", c.cookie)
		if got.Code != http.StatusSeeOther || got.Header().Get("Location") != c.want {
			t.Errorf("%s = %d to %q, want %q", c.path, got.Code, got.Header().Get("Location"), c.want)
		}
	}
	const form = "application/x-www-form-urlencoded"
	ended := call(t, s.handler(), http.MethodPost, "/api/v1/sign-in/ended", "logout_token=x", "X-Forwarded-For", "192.0.2.1", "Content-Type", form)
	wantProblem(t, ended, http.StatusTooManyRequests, codeTooMany)
	// From the engine itself it is read, and this one is not signed.
	ended = call(t, s.handler(), http.MethodPost, "/api/v1/sign-in/ended", "logout_token=x", "Content-Type", form)
	wantProblem(t, ended, http.StatusBadRequest, codeMalformed)
}

func TestAnotherSiteCannotUseUpAnAddress(t *testing.T) {
	handler, _ := limited(t, &clock{time.Unix(1000, 0)})
	const from, address = "X-Forwarded-For", "192.0.2.1"
	for _, kind := range []string{"image", "iframe", "empty", "script"} {
		for range 3 {
			got := call(t, handler, http.MethodGet, "/api/v1/page", "", from, address, "Sec-Fetch-Dest", kind)
			wantProblem(t, got, http.StatusForbidden, codeForeignOrigin)
		}
	}
	wantAllowed(t, handler, http.MethodGet, "/page", from, address, "Sec-Fetch-Dest", "document")
	wantAllowed(t, handler, http.MethodGet, "/open", from, address)
	wantRefused(t, handler, "60", http.MethodGet, "/open", from, address)
}

// Somebody with a stolen session could use up its requests.
func TestSigningOutAlwaysWorks(t *testing.T) {
	p := newPortal(t)
	hash := hashOf("a")
	s := newServer(slog.New(slog.DiscardHandler), func(*http.Request) (*session, error) { return &session{hash: hash}, nil })
	s.sessions = p.sessions
	s.registerSession()
	s.limits.session.burst, s.limits.changes.burst = 0, 0
	wantProblem(t, call(t, s.handler(), http.MethodGet, "/api/v1/session", ""), http.StatusTooManyRequests, codeTooMany)
	if got := call(t, s.handler(), http.MethodDelete, "/api/v1/session", ""); got.Code != http.StatusOK {
		t.Errorf("sign out = %d %s", got.Code, got.Body)
	}
}

func TestTheLimitCountsRequestsAtTheSameTime(t *testing.T) {
	l := newLimiter(50, time.Hour)
	var allowed atomic.Int32
	var all sync.WaitGroup
	for range 200 {
		all.Go(func() {
			if l.take("a") == 0 {
				allowed.Add(1)
			}
		})
	}
	all.Wait()
	if allowed.Load() != 50 {
		t.Errorf("%d requests were allowed, want 50", allowed.Load())
	}
}

func TestTooManyRequestsInASession(t *testing.T) {
	handler, _ := limited(t, &clock{time.Unix(1000, 0)})
	// It does not help to come from elsewhere.
	wantAllowed(t, handler, http.MethodGet, "/read", "Session", "a", "X-Forwarded-For", "192.0.2.1")
	wantAllowed(t, handler, http.MethodGet, "/read", "Session", "a", "X-Forwarded-For", "192.0.2.2")
	wantRefused(t, handler, "60", http.MethodGet, "/read", "Session", "a", "X-Forwarded-For", "192.0.2.3")
	wantAllowed(t, handler, http.MethodGet, "/read", "Session", "b", "X-Forwarded-For", "192.0.2.1")
}

func TestTooManyChangesInASession(t *testing.T) {
	handler, limits := limited(t, &clock{time.Unix(1000, 0)})
	limits.session.burst = 10
	wantAllowed(t, handler, http.MethodPost, "/change", "Session", "a")
	wantAllowed(t, handler, http.MethodPost, "/change", "Session", "a")
	wantRefused(t, handler, "60", http.MethodPost, "/change", "Session", "a")
	// Reading goes on.
	wantAllowed(t, handler, http.MethodGet, "/read", "Session", "a")
	wantAllowed(t, handler, http.MethodPost, "/change", "Session", "b")
}

// Otherwise the memory would grow with every visitor.
func TestTheLimitsForgetWhoIsQuiet(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	l := newLimiter(2, time.Minute)
	l.now = c.now
	l.take("a")
	l.take("b")
	c.Time = c.Add(2 * time.Minute)
	l.take("c")
	if len(l.full) != 1 {
		t.Errorf("remembers %d, want 1", len(l.full))
	}
}
