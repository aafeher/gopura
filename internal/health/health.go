// Package health looks at everything that the installation depends on, and says what is wrong.
package health

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/store"
)

// State says how bad a result is.
type State string

// The states of a result.
const (
	OK      State = "ok"
	Warning State = "warning" // Something will go wrong if nobody does anything.
	Problem State = "problem"
)

// Result is what one check has found. The texts for Check and Code are in health.json.
type Result struct {
	Check, Code string
	State       State
	// At and Count belong to some codes.
	At    *time.Time
	Count *int64
	// Err is the reason for whoever runs the server. It can name addresses of the installation, so it stays out of the interface.
	Err error
}

const (
	// Patience is how long one check may take.
	Patience = 10 * time.Second
	// The proxy renews an automatic certificate when a third of its time is left. So something is wrong by then, if less than
	// a quarter is left too: some last only a few days.
	certificateWarning = 14 * 24 * time.Hour
	oldestBackup       = 2 * 24 * time.Hour
	// The log is checked every hour, and that can take a while.
	oldestLogCheck = 2 * time.Hour
	// What is approved is compared with what is real every day.
	oldestDriftCheck = 2 * 24 * time.Hour
	// Clocks differ a little.
	clockError = time.Hour
)

// Database is what the checks need from the database.
type Database interface {
	Ping(ctx context.Context) error
	Queue(ctx context.Context) (store.Queue, error)
}

// Service is something that the portal needs and that can check itself.
type Service interface {
	Check(ctx context.Context) error
}

// Checker does the checks.
type Checker struct {
	Database Database
	Engine   Service
	// Mail is nil if there is no mail server.
	Mail Service
	// Entrance says how visitors get to the portal.
	Entrance config.Entrance
	// Host is the one that visitors use.
	Host string
	// SignInPath is what the proxy passes on to the sign-in engine.
	SignInPath string
	// StatusFolder is where the scripts on the server say what they have done. If it is empty, nothing is known about backups.
	StatusFolder string
	// Now is time.Now, except in tests.
	Now func() time.Time
}

// Run does all checks at the same time. The results have a fixed order.
func (c *Checker) Run(ctx context.Context) []Result {
	checks := []func(context.Context) []Result{c.database, c.engine, c.mail, c.entrance, c.backup}
	results := make([][]Result, len(checks))
	var running sync.WaitGroup
	for i, check := range checks {
		running.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, Patience)
			defer cancel()
			results[i] = check(ctx)
		})
	}
	running.Wait()
	var all []Result
	for _, result := range results {
		all = append(all, result...)
	}
	return all
}

func (c *Checker) database(ctx context.Context) []Result {
	if err := c.Database.Ping(ctx); err != nil {
		return []Result{{Check: "database", Code: "failed", State: Problem, Err: err}}
	}
	queue, err := c.Database.Queue(ctx)
	if err != nil {
		return []Result{{Check: "database", Code: "failed", State: Problem, Err: err}}
	}
	return []Result{{Check: "database", Code: "ok", State: OK}, jobs(queue), logOf(queue, c.Now()), drift(queue, c.Now())}
}

func jobs(queue store.Queue) Result {
	if queue.Failing > 0 {
		return Result{Check: "jobs", Code: "failing", State: Problem, Count: &queue.Failing}
	}
	if queue.GivenUp > 0 {
		return Result{Check: "jobs", Code: "given_up", State: Warning, Count: &queue.GivenUp}
	}
	return Result{Check: "jobs", Code: "ok", State: OK, Count: &queue.Open}
}

func logOf(queue store.Queue, now time.Time) Result {
	switch check := queue.LogCheck; {
	case check == nil:
		return Result{Check: "log", Code: "never", State: Problem}
	case check.Broken:
		return Result{Check: "log", Code: "broken", State: Problem, At: &check.At}
	case now.Sub(check.At) > oldestLogCheck:
		return Result{Check: "log", Code: "late", State: Problem, At: &check.At}
	default:
		return Result{Check: "log", Code: "ok", State: OK, At: &check.At}
	}
}

// drift says whether everybody has what is approved, and nothing else. Right after the first start nobody knows it yet.
func drift(queue store.Queue, now time.Time) Result {
	switch at := queue.DriftCheck; {
	case at == nil:
		return Result{Check: "drift", Code: "never", State: Warning}
	case now.Sub(*at) > oldestDriftCheck:
		return Result{Check: "drift", Code: "late", State: Problem, At: at}
	case queue.Drift > 0:
		return Result{Check: "drift", Code: "found", State: Warning, At: at, Count: &queue.Drift}
	default:
		return Result{Check: "drift", Code: "ok", State: OK, At: at}
	}
}

func (c *Checker) engine(ctx context.Context) []Result {
	if err := c.Engine.Check(ctx); err != nil {
		return []Result{{Check: "sign_in", Code: "failed", State: Problem, Err: err}}
	}
	return []Result{{Check: "sign_in", Code: "ok", State: OK}}
}

func (c *Checker) mail(ctx context.Context) []Result {
	if c.Mail == nil {
		return []Result{{Check: "mail", Code: "none", State: OK}}
	}
	if err := c.Mail.Check(ctx); err != nil {
		return []Result{{Check: "mail", Code: "failed", State: Problem, Err: err}}
	}
	return []Result{{Check: "mail", Code: "ok", State: OK}}
}

// entrance goes the way of a visitor, from the proxy on.
func (c *Checker) entrance(ctx context.Context) []Result {
	if c.Entrance.Proxy == "" {
		return nil
	}
	port := "443"
	if !c.Entrance.TLS {
		port = "80"
	}
	return c.through(ctx, net.JoinHostPort(c.Entrance.Proxy, port), c.Entrance.TLS)
}

// through asks the proxy at an address for the portal and the sign-in engine.
func (c *Checker) through(ctx context.Context, address string, encrypted bool) []Result {
	connection, err := new(net.Dialer).DialContext(ctx, "tcp", address)
	if err != nil {
		return []Result{closed(fmt.Errorf("reach the proxy: %w", err))}
	}
	defer func() { _ = connection.Close() }()
	// The authority can be one that only the browsers of the organization know, so nothing is said about it.
	settings := &tls.Config{ServerName: c.Host, InsecureSkipVerify: true} //nolint:gosec // Only a check, and nothing secret is sent.
	scheme := "http"
	var results []Result
	if encrypted {
		scheme = "https"
		secure := tls.Client(connection, settings)
		if err := secure.HandshakeContext(ctx); err != nil {
			return []Result{{Check: "certificate", Code: "failed", State: Problem, Err: fmt.Errorf("greet the proxy: %w", err)}}
		}
		results = append(results, certificate(secure.ConnectionState().PeerCertificates[0], c.Host, c.Now()))
	}
	client := http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "tcp", address)
			},
			TLSClientConfig:   settings,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for _, path := range []string{"/", c.SignInPath} {
		if err := ask(ctx, &client, scheme+"://"+c.Host+path); err != nil {
			return append(results, closed(fmt.Errorf("ask the proxy for %s: %w", path, err)))
		}
	}
	return append(results, Result{Check: "entrance", Code: "ok", State: OK})
}

func closed(err error) Result {
	return Result{Check: "entrance", Code: "failed", State: Problem, Err: err}
}

func certificate(found *x509.Certificate, host string, now time.Time) Result {
	left := found.NotAfter.Sub(now)
	result := Result{Check: "certificate", Code: "ok", State: OK, At: &found.NotAfter}
	switch err := found.VerifyHostname(host); {
	case err != nil:
		return Result{Check: "certificate", Code: "other_host", State: Problem, Err: err}
	case now.After(found.NotAfter):
		result.Code, result.State = "ended", Problem
	case now.Before(found.NotBefore):
		result.Code, result.State, result.At = "not_yet", Problem, &found.NotBefore
	case left < certificateWarning && left < found.NotAfter.Sub(found.NotBefore)/4:
		result.Code, result.State = "ends_soon", Warning
	}
	return result
}

// ask makes a request that every visitor may make.
func ask(ctx context.Context, client *http.Client, address string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err
		}
		return err
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the answer is %d", response.StatusCode)
	}
	return nil
}

func (c *Checker) backup(context.Context) []Result {
	if c.StatusFolder == "" {
		return nil
	}
	at, err := LastBackup(c.StatusFolder)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return []Result{{Check: "backup", Code: "never", State: Problem}}
	case err != nil:
		return []Result{{Check: "backup", Code: "failed", State: Problem, Err: err}}
	case at.Sub(c.Now()) > clockError:
		return []Result{{Check: "backup", Code: "failed", State: Problem, Err: fmt.Errorf("the last backup is from the future: %s", at)}}
	case c.Now().Sub(at) > oldestBackup:
		return []Result{{Check: "backup", Code: "old", State: Problem, At: &at}}
	}
	return []Result{{Check: "backup", Code: "ok", State: OK, At: &at}}
}

// LastBackup returns when backup.sh has made the last backup. The error is os.ErrNotExist if there has been none.
func LastBackup(folder string) (time.Time, error) {
	content, err := os.ReadFile(filepath.Join(folder, "backup")) //nolint:gosec // The operator chooses the folder.
	if err != nil {
		return time.Time{}, fmt.Errorf("read when the last backup was made: %w", err)
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(string(content)))
	if err != nil {
		return time.Time{}, fmt.Errorf("read when the last backup was made: %w", err)
	}
	return at, nil
}
