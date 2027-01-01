package health

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// Whoever collects the metrics asks every few seconds, and each check signs in at the sign-in engine.
	metricsAge = time.Minute
	// Less than the collector usually waits.
	metricsPatience = 5 * time.Second
)

// Metrics tells a monitoring system what the checks find, in the text format of Prometheus.
type Metrics struct {
	latest  *Latest
	version string
}

// NewMetrics returns the metrics of these checks. The mail server is left out: some limit how often somebody signs in, and
// a message that cannot be sent is a job that fails.
func NewMetrics(checker Checker, version string) *Metrics {
	checker.Mail = nil
	return &Metrics{latest: NewLatest(checker, metricsAge, metricsPatience), version: version}
}

// ServeHTTP answers with results that are at most a minute old.
func (m *Metrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	results, _, err := m.latest.Results(r.Context())
	if err != nil {
		return // Nobody waits any more.
	}
	_, _ = io.WriteString(w, write(results, m.version))
}

func write(results []Result, version string) string {
	var text strings.Builder
	metric := func(name, help string) {
		_, _ = fmt.Fprintf(&text, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
	}
	metric("gopura_info", "The version of the portal.")
	_, _ = fmt.Fprintf(&text, "gopura_info{version=%q} 1\n", version)
	metric("gopura_problem", "Whether a check of gopura doctor finds a problem.")
	for _, result := range results {
		if result.Check != "mail" {
			problem := 0
			if result.State == Problem {
				problem = 1
			}
			_, _ = fmt.Fprintf(&text, "gopura_problem{check=%q} %d\n", result.Check, problem)
		}
	}
	for _, result := range results {
		switch {
		case result.Check == "jobs":
			metric("gopura_jobs_failing", "Jobs that have failed five times or more, for more than ten minutes.")
			failing := int64(0)
			if result.Code == "failing" {
				failing = *result.Count
			}
			_, _ = fmt.Fprintf(&text, "gopura_jobs_failing %d\n", failing)
			// While jobs fail, the check does not say how many were given up.
			if result.Code != "failing" {
				metric("gopura_jobs_given_up", "Jobs that the portal no longer tries, such as a message that was not sent.")
				givenUp := int64(0)
				if result.Code == "given_up" {
					givenUp = *result.Count
				}
				_, _ = fmt.Fprintf(&text, "gopura_jobs_given_up %d\n", givenUp)
			}
		case result.Check == "drift":
			if result.Code == "ok" || result.Code == "found" {
				metric("gopura_access_differences", "Roles that people have without an approval, or do not have although they are approved.")
				open := int64(0)
				if result.Count != nil {
					open = *result.Count
				}
				_, _ = fmt.Fprintf(&text, "gopura_access_differences %d\n", open)
			}
		case result.At == nil:
		case result.Check == "log":
			metric("gopura_log_checked_timestamp_seconds", "When the portal last checked the log of what happened.")
			_, _ = fmt.Fprintf(&text, "gopura_log_checked_timestamp_seconds %d\n", result.At.Unix())
		case result.Check == "certificate" && result.Code != "not_yet":
			metric("gopura_certificate_end_timestamp_seconds", "When the certificate of the proxy ends.")
			_, _ = fmt.Fprintf(&text, "gopura_certificate_end_timestamp_seconds %d\n", result.At.Unix())
		case result.Check == "backup":
			metric("gopura_backup_timestamp_seconds", "When the last backup was made.")
			_, _ = fmt.Fprintf(&text, "gopura_backup_timestamp_seconds %d\n", result.At.Unix())
		}
	}
	return text.String()
}
