package jobs

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

type fakeDrift struct {
	noted   []store.Held
	checks  int
	started time.Time
	take    store.DriftToTake
}

func (f *fakeDrift) DriftScope(context.Context) (accounts, applications []string, err error) {
	return []string{"jane"}, []string{"wiki"}, nil
}

func (f *fakeDrift) NoteDrift(_ context.Context, held []store.Held, _ int, _ []string, started, now time.Time) error {
	f.checks++
	f.noted, f.started = held, started
	if now.Before(started) {
		return errors.New("it ends before it begins")
	}
	return nil
}

func (f *fakeDrift) DriftToTake(context.Context, string) (store.DriftToTake, error) {
	return f.take, nil
}

// An engine that does not answer must not look like one in which nobody has anything.
func TestACheckThatFailsNotesNothing(t *testing.T) {
	drift, engine := &fakeDrift{}, &fakeEngine{heldFails: errors.New("engine is down")}
	w := &driftCheckWorker{logger: slog.New(slog.DiscardHandler), drift: drift, engine: engine}
	job := &river.Job[store.DriftCheckJob]{JobRow: &rivertype.JobRow{Attempt: 1}}
	if err := w.Work(t.Context(), job); !errors.Is(err, engine.heldFails) || drift.checks != 0 {
		t.Errorf("%v, %d checks", err, drift.checks)
	}
	engine.heldFails, engine.held = nil, []keycloak.Held{{AccountID: "jane", Username: "jane", ApplicationID: "wiki", RoleKey: "viewer"}}
	if err := w.Work(t.Context(), job); err != nil || !slices.Equal(drift.noted, []store.Held{{AccountID: "jane", AccountName: "jane", ApplicationID: "wiki", RoleKey: "viewer"}}) {
		t.Errorf("%v, noted %v", err, drift.noted)
	}
}

func TestARoleThatNobodyApprovedIsTaken(t *testing.T) {
	engine := &fakeEngine{}
	w := &driftWorker{logger: slog.New(slog.DiscardHandler), drift: &fakeDrift{take: store.DriftToTake{AccountID: "jane", ApplicationID: "wiki", RoleKey: "viewer", RoleID: "7", Known: true}}, engine: engine}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := w.Work(ctx, &river.Job[store.DriftJob]{JobRow: &rivertype.JobRow{Attempt: 1}}); err != nil || !slices.Equal(engine.taken, []string{"jane wiki viewer 7 true"}) {
		t.Errorf("%v, taken %v", err, engine.taken)
	}
}
