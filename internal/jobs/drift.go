package jobs

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/riverqueue/river"

	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/mail"
	"github.com/aafeher/gopura/internal/store"
)

// driftCheckWorker compares what is approved with what the sign-in engine gives.
type driftCheckWorker struct {
	river.WorkerDefaults[store.DriftCheckJob]
	logger *slog.Logger
	drift  Drift
	engine Engine
}

// Timeout is longer than for the other jobs: every account is a few questions to the engine.
func (*driftCheckWorker) Timeout(*river.Job[store.DriftCheckJob]) time.Duration {
	return store.DriftPatience
}

// Work is called by the queue.
func (w *driftCheckWorker) Work(ctx context.Context, job *river.Job[store.DriftCheckJob]) error {
	err := w.compare(ctx)
	if err != nil && !errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		w.logger.Warn("what is approved could not be compared with what the sign-in engine gives. Trying again.",
			"attempt", job.Attempt, "error", err)
	}
	return err
}

func (w *driftCheckWorker) compare(ctx context.Context) error {
	// Before anything is read, so that whatever changes from now on is left to the next check.
	started := time.Now()
	accounts, applications, err := w.drift.DriftScope(ctx)
	if err != nil {
		return err
	}
	found, seen, err := w.engine.Held(ctx, accounts, applications)
	if err != nil {
		return err
	}
	held := make([]store.Held, len(found))
	for i, one := range found {
		held[i] = store.Held{AccountID: one.AccountID, AccountName: one.Username, ApplicationID: one.ApplicationID, RoleKey: one.RoleKey}
	}
	return w.drift.NoteDrift(ctx, held, seen, applications, started, time.Now())
}

// NextRetry is called by the queue.
func (*driftCheckWorker) NextRetry(job *river.Job[store.DriftCheckJob]) time.Time {
	return time.Now().Add(pauseAfter(job.Attempt))
}

// driftWorker takes a role from an account that has it without an approval.
type driftWorker struct {
	river.WorkerDefaults[store.DriftJob]
	logger *slog.Logger
	drift  Drift
	engine Engine
}

// Work is called by the queue.
func (w *driftWorker) Work(ctx context.Context, job *river.Job[store.DriftJob]) error {
	take, err := w.drift.DriftToTake(ctx, job.Args.DriftID)
	if err == nil {
		// If the portal knows the person, another job looks after the group of the role: it may be approved by now.
		err = w.engine.TakeRole(ctx, take.AccountID, take.ApplicationID, keycloak.Role{ID: take.RoleID, Key: take.RoleKey}, take.Known)
	}
	if errors.Is(err, keycloak.ErrStillHeld) {
		// To try again does not help. The next check finds the difference again.
		w.logger.Warn("a role that nobody has approved comes from another role in the sign-in engine. Remove it there.",
			"difference", job.Args.DriftID, "application", take.ApplicationID, "role", take.RoleKey)
		return nil
	}
	if err != nil && !errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		w.logger.Warn("a role that nobody has approved could not be taken away in the sign-in engine. Trying again.",
			"difference", job.Args.DriftID, "attempt", job.Attempt, "error", err)
	}
	return err
}

// NextRetry is called by the queue.
func (*driftWorker) NextRetry(job *river.Job[store.DriftJob]) time.Time {
	return time.Now().Add(pauseAfter(job.Attempt))
}

// driftNoticeWorker tells administrators by e-mail that something differs.
type driftNoticeWorker struct {
	river.WorkerDefaults[store.DriftNoticeJob]
	logger  *slog.Logger
	notices Notices
	mail    Mail
}

// Work is called by the queue.
func (w *driftNoticeWorker) Work(ctx context.Context, job *river.Job[store.DriftNoticeJob]) error {
	notice, needed, err := w.notices.DriftNotice(ctx, job.Args)
	if err == nil && needed {
		err = w.mail.Send(ctx, mail.Message{
			ID: "drift." + job.Args.CheckID + "." + job.Args.PersonID, To: notice.Email, Language: w.mail.Language(notice.Language),
			Text: "drift", Path: "/status", Values: map[string]string{"count": strconv.FormatInt(notice.Open, 10)},
		})
	}
	warnNotSent(w.logger, job.JobRow, err, "notice", "drift", "person", job.Args.PersonID)
	return err
}

// Timeout is called by the queue.
func (*driftNoticeWorker) Timeout(*river.Job[store.DriftNoticeJob]) time.Duration {
	return mail.Patience + 10*time.Second
}

// NextRetry is called by the queue.
func (*driftNoticeWorker) NextRetry(job *river.Job[store.DriftNoticeJob]) time.Time {
	return nextMail(job.Attempt)
}
