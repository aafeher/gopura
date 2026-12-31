package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/health"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/mail"
	"github.com/aafeher/gopura/internal/store"
	"github.com/aafeher/gopura/locales"
)

// unusable is a database that the portal does not even start with.
type unusable struct{ err error }

func (u unusable) Ping(context.Context) error                 { return u.err }
func (u unusable) Queue(context.Context) (store.Queue, error) { return store.Queue{}, u.err }

// newChecker returns the checks for an installation with these settings.
func newChecker(cfg config.Config, db health.Database, engine health.Service, sender *mail.Sender) (*health.Checker, error) {
	portal, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("read the address of the portal: %w", err)
	}
	c := &health.Checker{Database: db, Engine: engine, Entrance: cfg.Entrance, Host: portal.Hostname(), SignInPath: keycloak.PublicPath, StatusFolder: cfg.StatusFolder, Now: time.Now}
	if cfg.Mail.Host != "" {
		c.Mail = sender
	}
	return c, nil
}

// doctor checks everything that the installation depends on, and prints what it finds and what helps. It works while the
// portal is down too. Healthy is false if there is a problem.
func doctor(ctx context.Context, cfg config.Config, stdout io.Writer) (healthy bool, err error) {
	engine, err := keycloak.New(cfg.Keycloak, cfg.URL, cfg.Mail, cfg.Language, slog.New(slog.DiscardHandler))
	if err != nil {
		return false, err
	}
	sender, err := mail.New(cfg.Mail, cfg.URL, cfg.Language)
	if err != nil {
		return false, err
	}
	var database health.Database
	if db, err := store.Open(ctx, cfg.Database); err != nil {
		database = unusable{err}
	} else {
		defer db.Close()
		database = db
	}
	checker, err := newChecker(cfg, database, engine, sender)
	if err != nil {
		return false, err
	}
	return tell(stdout, checker.Run(ctx), cfg.TimeZone)
}

// tell prints the results.
func tell(stdout io.Writer, results []health.Result, zone *time.Location) (healthy bool, err error) {
	var texts map[string]map[string]json.RawMessage
	if err := json.Unmarshal(locales.Health, &texts); err != nil {
		return false, fmt.Errorf("read the texts: %w", err)
	}
	healthy = true
	for _, result := range results {
		var title string
		var words struct{ Text, Fix string }
		if err := json.Unmarshal(texts[result.Check]["title"], &title); err != nil {
			return false, fmt.Errorf("read the title of %q: %w", result.Check, err)
		}
		if err := json.Unmarshal(texts[result.Check][result.Code], &words); err != nil {
			return false, fmt.Errorf("read the text of %q for %q: %w", result.Code, result.Check, err)
		}
		if result.State == health.Problem {
			healthy = false
		}
		_, _ = fmt.Fprintf(stdout, "%-8s %s: %s\n", result.State, title, fill(words.Text, result, zone))
		if result.Err != nil {
			_, _ = fmt.Fprintf(stdout, "%-8s Reason: %s\n", "", strings.ReplaceAll(result.Err.Error(), "\n", "; "))
		}
		if words.Fix != "" {
			_, _ = fmt.Fprintf(stdout, "%-8s What helps: %s\n", "", words.Fix)
		}
	}
	return healthy, nil
}

func fill(text string, result health.Result, zone *time.Location) string {
	if result.At != nil {
		text = strings.ReplaceAll(text, "{date}", result.At.In(zone).Format("2006-01-02 15:04 MST"))
	}
	if result.Count != nil {
		text = strings.ReplaceAll(text, "{count}", strconv.FormatInt(*result.Count, 10))
	}
	return text
}
