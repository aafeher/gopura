package api

import (
	"context"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

// limits keep one visitor from keeping the portal busy for the others. They are in memory, because there is one portal.
// A request that needs a session and has none is only refused, not counted: whoever is behind the same address must be able
// to go on, and only the look into the database tells them apart.
type limits struct {
	// address counts the requests to what is open to everybody. A whole office can share one address.
	address *limiter
	// session counts everything that a signed-in person does.
	session *limiter
	// changes counts what is not only reading, on top of that: it can send e-mails to others.
	changes *limiter
}

func newLimits() limits {
	return limits{
		address: newLimiter(600, time.Second/10),
		session: newLimiter(600, time.Second/10),
		changes: newLimiter(120, time.Second/2),
	}
}

// limiter lets everybody make a number of requests at once. Each of them comes back after a pause.
type limiter struct {
	burst int
	pause time.Duration
	now   func() time.Time

	mu sync.Mutex
	// full says when all requests of somebody will have come back.
	full    map[string]time.Time
	cleaned time.Time
}

func newLimiter(burst int, pause time.Duration) *limiter {
	return &limiter{burst: burst, pause: pause, now: time.Now, full: map[string]time.Time{}}
}

// take counts a request. If there were too many it returns how long to wait, otherwise 0.
func (l *limiter) take(who string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now, longest := l.now(), time.Duration(l.burst)*l.pause
	if now.Sub(l.cleaned) >= longest {
		for key, full := range l.full {
			if !full.After(now) {
				delete(l.full, key)
			}
		}
		l.cleaned = now
	}
	full := l.full[who]
	if full.Before(now) {
		full = now
	}
	full = full.Add(l.pause)
	if wait := full.Sub(now) - longest; wait > 0 {
		return wait
	}
	l.full[who] = full
	return 0
}

// visitor returns the address of who sends a request, as the proxy names it. It is empty for a request from inside, of
// the sign-in engine: only the proxy can be reached from outside, and it replaces what a visitor claims.
func visitor(r *http.Request) string {
	named := r.Header.Get("X-Forwarded-For")
	address, err := netip.ParseAddr(named)
	if err != nil {
		return named
	}
	address = address.Unmap()
	if address.Is4() {
		return address.String()
	}
	// Whoever has one address of IPv6 has at least this network.
	network, _ := address.WithZone("").Prefix(64)
	return network.String()
}

// limitVisitor counts a request to an operation that is open to everybody, and goes on with it if there were not too many.
func (s *server) limitVisitor(ctx huma.Context, next func(huma.Context)) {
	r, w := humago.Unwrap(ctx)
	page, _ := ctx.Operation().Metadata[pageKey].(bool)
	// Another site could load the address as an image again and again, in the browser of somebody in the office. That
	// must not count for the office.
	if from := r.Header.Get("Sec-Fetch-Dest"); page && from != "" && from != "document" {
		fail(codeForeignOrigin).write(w)
		return
	}
	who := visitor(r)
	switch {
	case who == "":
		next(ctx)
	case page:
		// The operation knows where to lead the person.
		next(huma.WithValue(ctx, busyKey{}, s.limits.address.take(who) > 0))
	case s.within(ctx, s.limits.address, who):
		next(ctx)
	}
}

// busy says whether too many requests came from the address of a person who sees the answer.
func busy(ctx context.Context) bool {
	is, _ := ctx.Value(busyKey{}).(bool)
	return is
}

// limitSession counts a request of somebody who is signed in. It returns false if it has refused it.
func (s *server) limitSession(ctx huma.Context, current *session) bool {
	// Otherwise somebody with a stolen session could keep its owner from ending it.
	if unlimited, _ := ctx.Operation().Metadata[unlimitedKey].(bool); unlimited {
		return true
	}
	who := string(current.hash[:])
	return s.within(ctx, s.limits.session, who) &&
		(ctx.Method() == http.MethodGet || s.within(ctx, s.limits.changes, who))
}

func (s *server) within(ctx huma.Context, l *limiter, who string) bool {
	wait := l.take(who)
	if wait == 0 {
		return true
	}
	_, w := humago.Unwrap(ctx)
	w.Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
	fail(codeTooMany).write(w)
	return false
}
