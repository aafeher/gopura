package health

import (
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/store"
)

func TestWhatDiffersIsSeen(t *testing.T) {
	at := func(ago time.Duration) *time.Time { return new(now.Add(-ago)) }
	for _, test := range []struct {
		queue store.Queue
		code  string
		state State
		gauge string
	}{
		{store.Queue{}, "never", Warning, ""},
		{store.Queue{DriftCheck: at(time.Hour)}, "ok", OK, "gopura_access_differences 0"},
		{store.Queue{DriftCheck: at(time.Hour), Drift: 2}, "found", Warning, "gopura_access_differences 2"},
		{store.Queue{DriftCheck: at(3 * 24 * time.Hour), Drift: 2}, "late", Problem, ""},
	} {
		got := drift(test.queue, now)
		said := write([]Result{got}, "")
		if got.Code != test.code || got.State != test.state || !strings.Contains(said, test.gauge) || test.gauge == "" && strings.Contains(said, "differences") {
			t.Errorf("%+v, want %s; metrics %s", got, test.code, said)
		}
	}
}
