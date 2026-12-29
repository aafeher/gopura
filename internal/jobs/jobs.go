// Package jobs does what must not be lost if another service is down. A job is written to the database together with the
// change that needs it, and is repeated until it succeeds.
package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

// Short enough that an engine that is back does not wait long, and long enough that the list of failures stays small.
const longestPause = 5 * time.Minute

// Engine is what the jobs need from the sign-in engine.
type Engine interface {
	SetEnabled(ctx context.Context, id string, enabled bool) error
	FindAccount(ctx context.Context, username, email string) (string, error)
}

// People is what the jobs need from the database.
type People interface {
	Person(ctx context.Context, id string) (store.PersonDetail, error)
	ChangeAccount(ctx context.Context, id, previous, next, email string, now time.Time) error
}

// Start does the jobs in the background until the context ends. Wait returns when the last one has stopped.
func Start(ctx context.Context, logger *slog.Logger, db *store.Store, engine Engine) (wait func(), err error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &accountWorker{logger: logger, people: db, engine: engine})
	return db.Work(ctx, logger, workers)
}

// accountWorker passes on whether somebody may sign in.
type accountWorker struct {
	river.WorkerDefaults[store.AccountJob]
	logger *slog.Logger
	people People
	engine Engine
}

// Work is called by the queue.
func (w *accountWorker) Work(ctx context.Context, job *river.Job[store.AccountJob]) error {
	person, err := w.people.Person(ctx, job.Args.PersonID)
	for err == nil {
		account, enabled := person.KeycloakUserID, person.Status != store.StatusLeft
		err = w.engine.SetEnabled(ctx, account, enabled)
		if errors.Is(err, keycloak.ErrNoAccount) {
			err = w.findAccount(ctx, person)
		}
		if err != nil {
			break
		}
		// Another job for the same person may have been faster. Whoever writes last looks once more, so the end is right.
		person, err = w.people.Person(ctx, job.Args.PersonID)
		if err == nil && person.KeycloakUserID == account && (person.Status != store.StatusLeft) == enabled {
			return nil
		}
	}
	if !errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		w.logger.Warn("whether somebody may sign in could not be passed on. Trying again.",
			"person", job.Args.PersonID, "attempt", job.Attempt, "error", err)
	}
	return err
}

// findAccount looks for an account that the portal has not noted, because sending an invitation again stopped halfway. The
// store refuses it for whoever has signed in once: another person may have the user name by now.
func (w *accountWorker) findAccount(ctx context.Context, person store.PersonDetail) error {
	email := ""
	if person.Email != nil {
		email = *person.Email
	}
	account, err := w.engine.FindAccount(ctx, person.Username, email)
	if err == nil {
		err = w.people.ChangeAccount(ctx, person.ID, person.KeycloakUserID, account, email, time.Now())
	}
	switch {
	case err == nil, errors.Is(err, store.ErrLeft):
		return nil
	case errors.Is(err, keycloak.ErrNoAccount), errors.Is(err, store.ErrPersonChanged):
		w.logger.Warn("somebody has no account in the sign-in engine", "person", person.ID)
		return nil
	}
	return err
}

// NextRetry is called by the queue. The pauses get longer, but not as long as those of the queue itself.
func (w *accountWorker) NextRetry(job *river.Job[store.AccountJob]) time.Time {
	return time.Now().Add(pauseAfter(job.Attempt))
}

func pauseAfter(attempt int) time.Duration {
	// 2 to the power of 9 seconds is longer than the longest pause.
	return min(time.Second<<min(max(attempt-1, 0), 9), longestPause)
}
