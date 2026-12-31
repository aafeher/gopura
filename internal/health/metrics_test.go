package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/store"
)

type counted struct{ times *int }

func (c counted) Check(context.Context) error { *c.times++; return nil }

func TestTheMetrics(t *testing.T) {
	clock, engine, mail := now, 0, 0
	queue := store.Queue{Failing: 2, LogCheck: checked(time.Hour)}
	metrics := NewMetrics(Checker{
		Database: database{queue: queue}, Engine: counted{&engine}, Mail: counted{&mail}, StatusFolder: t.TempDir(),
		Now: func() time.Time { return clock },
	}, "v1.2.3")
	read := func() string {
		answer := httptest.NewRecorder()
		metrics.ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
		return answer.Body.String()
	}
	said := read()
	for _, line := range []string{
		`gopura_info{version="v1.2.3"} 1`, `gopura_problem{check="database"} 0`, `gopura_problem{check="jobs"} 1`, `gopura_problem{check="backup"} 1`,
		"gopura_jobs_failing 2", "gopura_log_checked_timestamp_seconds 1812452400",
	} {
		if !strings.Contains(said, "\n"+line+"\n") {
			t.Errorf("no line %q in\n%s", line, said)
		}
	}
	for _, test := range []struct {
		queue store.Queue
		want  string
	}{{store.Queue{}, "gopura_jobs_given_up 0"}, {store.Queue{GivenUp: 3}, "gopura_jobs_given_up 3"}} {
		if said := write([]Result{jobs(test.queue)}, ""); !strings.Contains(said, "\n"+test.want+"\n") {
			t.Errorf("no line %q in\n%s", test.want, said)
		}
	}
	// Nothing is said about what is not known.
	for _, part := range []string{"mail", "given_up", "gopura_backup_timestamp", "gopura_certificate"} {
		if strings.Contains(said, part) {
			t.Errorf("%q is in\n%s", part, said)
		}
	}
	clock = clock.Add(59 * time.Second)
	read()
	if engine != 1 {
		t.Errorf("asked the engine %d times within a minute", engine)
	}
	clock = clock.Add(time.Second)
	read()
	if engine != 2 || mail != 0 {
		t.Errorf("asked the engine %d times and the mail server %d times, want 2 and 0", engine, mail)
	}
}
