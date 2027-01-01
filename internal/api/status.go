package api

import (
	"context"
	"net/http"
	"time"

	"github.com/aafeher/gopura/internal/health"
)

// Status shows whether everything works that the installation depends on.
type Status struct{ latest *health.Latest }

// Long enough that nobody can make the portal sign in at the mail server all the time, and short enough to try again after a
// repair.
const statusAge = 10 * time.Second

// NewStatus returns the results of these checks.
func NewStatus(checker health.Checker) *Status {
	return &Status{health.NewLatest(checker, statusAge, health.Patience)}
}

// CheckResult is exported because its name becomes the name of the type in the client.
type CheckResult struct {
	Check string     `json:"check" enum:"database,jobs,log,drift,sign_in,mail,certificate,entrance,backup"`
	Code  string     `json:"code" enum:"backup.failed,backup.never,backup.ok,backup.old,certificate.ended,certificate.ends_soon,certificate.failed,certificate.not_yet,certificate.ok,certificate.other_host,database.failed,database.ok,drift.found,drift.late,drift.never,drift.ok,entrance.failed,entrance.ok,jobs.failing,jobs.given_up,jobs.ok,log.broken,log.late,log.never,log.ok,mail.failed,mail.none,mail.ok,sign_in.failed,sign_in.ok" doc:"The check and what it has found"`
	State string     `json:"state" enum:"ok,problem,warning"`
	At    *time.Time `json:"at,omitempty" doc:"The moment that belongs to the result, such as the end of the certificate"`
	Count *int64     `json:"count,omitempty"`
}

// StatusReport is exported for the same reason.
type StatusReport struct {
	CheckedAt time.Time     `json:"checkedAt"`
	Checks    []CheckResult `json:"checks" nullable:"false"`
}

type statusOutput struct{ Body StatusReport }

func (s *server) registerStatus() {
	register(s, operation{
		id: "get-status", method: http.MethodGet, path: "/status", summary: "Whether everything works that the installation depends on",
		permission: permissionAdministrator,
	}, func(ctx context.Context, _ *struct{}) (*statusOutput, error) { return s.status.get(ctx) })
}

// get leaves out the reasons: they name addresses of the installation, and belong to whoever runs the server.
func (s *Status) get(ctx context.Context) (*statusOutput, error) {
	results, at, err := s.latest.Results(ctx)
	if err != nil {
		return nil, err
	}
	report := StatusReport{CheckedAt: at, Checks: make([]CheckResult, len(results))}
	for i, r := range results {
		report.Checks[i] = CheckResult{Check: r.Check, Code: r.Check + "." + r.Code, State: string(r.State), At: r.At, Count: r.Count}
	}
	return &statusOutput{report}, nil
}
