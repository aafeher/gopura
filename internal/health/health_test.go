package health

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/store"
)

var now = time.Date(2027, 6, 8, 12, 0, 0, 0, time.UTC)

type database struct {
	lost  error
	queue store.Queue
}

func (d database) Ping(context.Context) error                 { return d.lost }
func (d database) Queue(context.Context) (store.Queue, error) { return d.queue, d.lost }

type service struct{ err error }

func (s service) Check(context.Context) error { return s.err }

func checked(ago time.Duration) *store.LogCheck {
	return &store.LogCheck{At: now.Add(-ago)}
}

func said(results []Result) string {
	var words []string
	for _, r := range results {
		words = append(words, fmt.Sprintf("%s.%s:%s", r.Check, r.Code, r.State))
	}
	return strings.Join(words, " ")
}

func TestEveryProblemIsFound(t *testing.T) {
	down := errors.New("down")
	broken := &store.LogCheck{At: now, Broken: true}
	for name, test := range map[string]struct {
		c    Checker
		want string
	}{
		"nothing wrong": {
			Checker{Database: database{queue: store.Queue{Open: 3, LogCheck: checked(time.Hour)}}, Engine: service{}, Mail: service{}},
			"database.ok:ok jobs.ok:ok log.ok:ok drift.never:warning sign_in.ok:ok mail.ok:ok",
		},
		"everything down": {
			Checker{Database: database{lost: down}, Engine: service{down}, Mail: service{down}},
			"database.failed:problem sign_in.failed:problem mail.failed:problem",
		},
		"jobs that fail, a log that nobody checks": {
			Checker{Database: database{queue: store.Queue{Open: 3, Failing: 1}}, Engine: service{}},
			"database.ok:ok jobs.failing:problem log.never:problem drift.never:warning sign_in.ok:ok mail.none:ok",
		},
		"a changed log": {
			Checker{Database: database{queue: store.Queue{LogCheck: broken}}, Engine: service{}},
			"database.ok:ok jobs.ok:ok log.broken:problem drift.never:warning sign_in.ok:ok mail.none:ok",
		},
		"messages that nobody got": {
			Checker{Database: database{queue: store.Queue{GivenUp: 2, LogCheck: checked(0)}}, Engine: service{}},
			"database.ok:ok jobs.given_up:warning log.ok:ok drift.never:warning sign_in.ok:ok mail.none:ok",
		},
		"a check of the log long ago": {
			Checker{Database: database{queue: store.Queue{LogCheck: checked(3 * time.Hour)}}, Engine: service{}},
			"database.ok:ok jobs.ok:ok log.late:problem drift.never:warning sign_in.ok:ok mail.none:ok",
		},
	} {
		test.c.Now = func() time.Time { return now }
		if got := said(test.c.Run(t.Context())); got != test.want {
			t.Errorf("%s:\n%s, want\n%s", name, got, test.want)
		}
	}
}

func TestTheAgeOfTheBackup(t *testing.T) {
	folder := t.TempDir()
	c := Checker{StatusFolder: folder, Now: func() time.Time { return now }}
	if got := said(c.backup(t.Context())); got != "backup.never:problem" {
		t.Errorf("without a backup: %s", got)
	}
	for content, want := range map[string]string{
		"2027-06-08T03:00:00Z\n": "backup.ok:ok", "2027-06-06T11:59:00Z\n": "backup.old:problem", "yesterday": "backup.failed:problem", "2027-06-09T03:00:00Z": "backup.failed:problem", "": "backup.failed:problem",
	} {
		if err := os.WriteFile(filepath.Join(folder, "backup"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := said(c.backup(t.Context())); got != want {
			t.Errorf("%q: %s, want %s", content, got, want)
		}
	}
	if got := (&Checker{}).backup(t.Context()); got != nil {
		t.Errorf("without a folder: %v", got)
	}
}

func TestTheCertificate(t *testing.T) {
	const day = 24 * time.Hour
	for name, test := range map[string]struct {
		host     string
		from, to time.Duration
		want     string
	}{
		"good":             {"gopura.test", -day, 15 * day, "certificate.ok:ok"},
		"of another host":  {"other.test", -day, 15 * day, "certificate.other_host:problem"},
		"about to end":     {"gopura.test", -77 * day, 13 * day, "certificate.ends_soon:warning"},
		"of a few days":    {"gopura.test", -3 * day, 3 * day, "certificate.ok:ok"},
		"at its end":       {"gopura.test", -2 * day, -time.Second, "certificate.ended:problem"},
		"of the next week": {"gopura.test", 7 * day, 90 * day, "certificate.not_yet:problem"},
	} {
		found := &x509.Certificate{DNSNames: []string{"gopura.test"}, NotBefore: now.Add(test.from), NotAfter: now.Add(test.to)}
		if got := said([]Result{certificate(found, test.host, now)}); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}

func TestTheWayThroughTheProxy(t *testing.T) {
	down, host := "", ""
	proxy := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host = r.Host
		if r.URL.Path == down {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	proxy.StartTLS()
	defer proxy.Close()
	// Its certificate is for this name.
	c := Checker{Host: "example.com", SignInPath: "/engine", Now: time.Now}
	through := func(encrypted bool) string {
		return said(c.through(t.Context(), proxy.Listener.Addr().String(), encrypted))
	}
	if got := through(true); got != "certificate.ok:ok entrance.ok:ok" || host != "example.com" {
		t.Errorf("a proxy that works: %s, asked for %q", got, host)
	}
	// So the proxy answers if what is behind it is down.
	for _, down = range []string{"/", "/engine"} {
		if got := through(true); got != "certificate.ok:ok entrance.failed:problem" {
			t.Errorf("without %s: %s", down, got)
		}
	}
	// This server speaks TLS only.
	if got := through(false); got != "entrance.failed:problem" {
		t.Errorf("without TLS: %s", got)
	}
	c.Entrance = config.Entrance{Proxy: "127.0.0.254", TLS: true}
	if got := said(c.entrance(t.Context())); got != "entrance.failed:problem" {
		t.Errorf("no proxy: %s", got)
	}
}
