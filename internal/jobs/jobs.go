// Package jobs does what must not be lost if another service is down. A job is written to the database together with the
// change that needs it, and is repeated until it succeeds.
package jobs

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/audit"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/mail"
	"github.com/aafeher/gopura/internal/store"
)

// Short enough that an engine that is back does not wait long, and long enough that the list of failures stays small.
const longestPause = 5 * time.Minute

// Engine is what the jobs need from the sign-in engine.
type Engine interface {
	SetEnabled(ctx context.Context, id string, enabled bool) error
	FindAccount(ctx context.Context, username, email string) (string, error)
	SetUpApplication(ctx context.Context, application keycloak.Application) (client string, groups map[string]string, err error)
	JoinRole(ctx context.Context, userID, applicationKey string, role keycloak.Role) error
	LeaveRole(ctx context.Context, userID, applicationKey string, role keycloak.Role) error
	Held(ctx context.Context, expected, applications []string) (held []keycloak.Held, accounts int, err error)
	TakeRole(ctx context.Context, userID, applicationID string, role keycloak.Role, known bool) error
}

// People is what the jobs need from the database.
type People interface {
	Person(ctx context.Context, id string) (store.PersonDetail, error)
	ChangeAccount(ctx context.Context, id, previous, next, email string, now time.Time) error
}

// Applications is what the jobs need from the database to set up applications.
type Applications interface {
	Application(ctx context.Context, id string) (store.ApplicationDetail, error)
	ApplicationIsUncertain(ctx context.Context, id string) error
	ApplicationIsSetUp(ctx context.Context, id string, version time.Time, client string, groups map[string]string) error
}

// Memberships is what the jobs need from the database to pass on who has a role.
type Memberships interface {
	Membership(ctx context.Context, personID, roleID string) (store.Membership, error)
	ArePassedOn(ctx context.Context, workItems []string, now time.Time) error
}

// Expiry is what the jobs need from the database to end what has expired.
type Expiry interface {
	Leave(ctx context.Context, today, now time.Time) error
	Expire(ctx context.Context, today, now time.Time) error
}

// Reminders is what the jobs need from the database to remind those who have to decide, and to go on with the reviews.
type Reminders interface {
	Remind(ctx context.Context, today, now time.Time) error
	AdvanceReviews(ctx context.Context, today, now time.Time) error
	RemindOfTasks(ctx context.Context, today, now time.Time) error
}

// Drift is what the jobs need from the database to compare what is approved with what is real.
type Drift interface {
	DriftScope(ctx context.Context) (accounts, applications []string, err error)
	NoteDrift(ctx context.Context, held []store.Held, accounts int, applications []string, started, now time.Time) error
	DriftToTake(ctx context.Context, id string) (store.DriftToTake, error)
}

// Log is what the jobs need from the database to sign the log.
type Log interface {
	CheckLog(ctx context.Context, checkpoint func(audit.Checkpoint) error, see func(audit.End) error) (audit.End, error)
	AddCheckpoint(ctx context.Context, checkpoint audit.Checkpoint) error
}

// Notices is what the jobs need from the database to write messages.
type Notices interface {
	Notice(ctx context.Context, job store.NoticeJob, today time.Time) (notice store.Notice, needed bool, err error)
	ReviewNotice(ctx context.Context, job store.ReviewNoticeJob, today time.Time) (notice store.ReviewNotice, needed bool, err error)
	DriftNotice(ctx context.Context, job store.DriftNoticeJob) (notice store.DriftNotice, needed bool, err error)
	TaskNotice(ctx context.Context, job store.TaskNoticeJob, today time.Time) (notice store.TaskNotice, needed bool, err error)
	TellDoers(ctx context.Context, job store.TaskNoticeJob, today time.Time) error
}

// Mail sends a message.
type Mail interface {
	Send(ctx context.Context, message mail.Message) error
	Language(chosen string) string
}

// Start does the jobs in the background until the context ends. Wait returns when the last one has stopped. A day ends in the
// time zone of the organization.
func Start(ctx context.Context, logger *slog.Logger, db *store.Store, engine Engine, sender Mail, signer *audit.Signer, zone *time.Location) (wait func(), err error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &accountWorker{logger: logger, people: db, engine: engine})
	river.AddWorker(workers, &applicationWorker{logger: logger, applications: db, engine: engine})
	river.AddWorker(workers, &membershipWorker{logger: logger, memberships: db, engine: engine})
	river.AddWorker(workers, &noticeWorker{logger: logger, notices: db, mail: sender, zone: zone})
	river.AddWorker(workers, &reviewNoticeWorker{logger: logger, notices: db, mail: sender, zone: zone})
	river.AddWorker(workers, &taskNoticeWorker{logger: logger, notices: db, mail: sender, zone: zone})
	river.AddWorker(workers, &expiryWorker{logger: logger, access: db, zone: zone})
	river.AddWorker(workers, &reminderWorker{logger: logger, reminders: db, zone: zone})
	river.AddWorker(workers, &driftCheckWorker{logger: logger, drift: db, engine: engine})
	river.AddWorker(workers, &driftWorker{logger: logger, drift: db, engine: engine})
	river.AddWorker(workers, &driftNoticeWorker{logger: logger, notices: db, mail: sender})
	river.AddWorker(workers, &checkpointWorker{logger: logger, log: db, signer: signer})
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
			if person.Status == store.StatusInvited {
				// The invitation is being sent again, or that stopped halfway. A new account is enabled from the start, and
				// whoever sends the invitation notes it. If this job were faster, no mail would go out.
				return nil
			}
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

// applicationWorker makes an application with its roles in the sign-in engine what the portal says.
type applicationWorker struct {
	river.WorkerDefaults[store.ApplicationJob]
	logger       *slog.Logger
	applications Applications
	engine       Engine
}

// Work is called by the queue.
func (w *applicationWorker) Work(ctx context.Context, job *river.Job[store.ApplicationJob]) error {
	err := w.setUp(ctx, job.Args.ApplicationID)
	if err != nil && !errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		w.logger.Warn("an application could not be set up in the sign-in engine. Trying again.",
			"application", job.Args.ApplicationID, "attempt", job.Attempt, "error", err)
	}
	return err
}

func (w *applicationWorker) setUp(ctx context.Context, id string) error {
	application, err := w.applications.Application(ctx, id)
	for err == nil {
		wanted := keycloak.Application{
			ID: application.ID, Key: application.Key, EntityID: application.EntityID, Enabled: application.Status == store.ApplicationActive, URL: application.URL,
			RedirectURIs: application.RedirectURIs, LogoutURL: application.LogoutURL, PKCE: application.PKCE, SignatureAlgorithm: application.SignatureAlgorithm,
			Roles: make([]keycloak.Role, len(application.Roles)),
		}
		for i, role := range application.Roles {
			wanted.Roles[i] = keycloak.Role{ID: role.ID, Key: role.Key}
		}
		client, groups, err := w.engine.SetUpApplication(ctx, wanted)
		if err != nil {
			// It may have stopped halfway, after a faster job had noted a newer version. The time of this one may be up.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			return errors.Join(err, w.applications.ApplicationIsUncertain(ctx, id))
		}
		version := application.Version
		if err := w.applications.ApplicationIsSetUp(ctx, id, version, client, groups); err != nil {
			return err
		}
		// As for an account: whoever writes last looks once more, so the end is right.
		application, err = w.applications.Application(ctx, id)
		if err != nil || application.Version.Equal(version) {
			return err
		}
	}
	return err
}

// NextRetry is called by the queue.
func (w *applicationWorker) NextRetry(job *river.Job[store.ApplicationJob]) time.Time {
	return time.Now().Add(pauseAfter(job.Attempt))
}

// membershipWorker puts people into the groups of the roles that they have, and takes them out when a role has ended.
type membershipWorker struct {
	river.WorkerDefaults[store.MembershipJob]
	logger      *slog.Logger
	memberships Memberships
	engine      Engine
}

// Work is called by the queue.
func (w *membershipWorker) Work(ctx context.Context, job *river.Job[store.MembershipJob]) error {
	err := w.passOn(ctx, job.Args)
	if err != nil && !errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		w.logger.Warn("whether somebody has a role could not be passed on to the sign-in engine. Trying again.",
			"person", job.Args.PersonID, "role", job.Args.RoleID, "attempt", job.Attempt, "error", err)
	}
	return err
}

func (w *membershipWorker) passOn(ctx context.Context, wanted store.MembershipJob) error {
	membership, err := w.memberships.Membership(ctx, wanted.PersonID, wanted.RoleID)
	for err == nil {
		role := keycloak.Role{ID: wanted.RoleID, Key: membership.RoleKey}
		if membership.AssignmentID != "" {
			// If the application is not set up yet, this fails and is repeated.
			err = w.engine.JoinRole(ctx, membership.KeycloakUserID, membership.ApplicationKey, role)
		} else {
			// Always, even if another job has done it: an earlier attempt to join may have arrived only after that.
			err = w.engine.LeaveRole(ctx, membership.KeycloakUserID, membership.ApplicationKey, role)
			if errors.Is(err, keycloak.ErrNoAccount) {
				err = nil // Nobody can sign in with it either.
			}
		}
		if err != nil {
			return err
		}
		// As for an account: whoever writes last looks once more, so the end is right.
		before := membership
		membership, err = w.memberships.Membership(ctx, wanted.PersonID, wanted.RoleID)
		if err == nil && membership.AssignmentID == before.AssignmentID {
			// Only what was known before the call. What ends meanwhile has a job of its own.
			return w.memberships.ArePassedOn(ctx, before.OpenItems, time.Now())
		}
	}
	return err
}

// NextRetry is called by the queue.
func (w *membershipWorker) NextRetry(job *river.Job[store.MembershipJob]) time.Time {
	return time.Now().Add(pauseAfter(job.Attempt))
}

// expiryWorker ends what has expired, and deactivates whoever has left.
type expiryWorker struct {
	river.WorkerDefaults[store.ExpiryJob]
	logger *slog.Logger
	access Expiry
	zone   *time.Location
}

// Work is called by the queue.
func (w *expiryWorker) Work(ctx context.Context, job *river.Job[store.ExpiryJob]) error {
	now := time.Now()
	today := access.Today(now, w.zone)
	// Both, even if one of them fails.
	err := errors.Join(w.access.Leave(ctx, today, now), w.access.Expire(ctx, today, now))
	if err != nil && !errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		w.logger.Warn("what has expired could not be ended. Trying again.", "attempt", job.Attempt, "error", err)
	}
	return err
}

// NextRetry is called by the queue.
func (w *expiryWorker) NextRetry(job *river.Job[store.ExpiryJob]) time.Time {
	return time.Now().Add(pauseAfter(job.Attempt))
}

// reminderWorker reminds those who have to decide, and goes on with the reviews.
type reminderWorker struct {
	river.WorkerDefaults[store.ReminderJob]
	logger    *slog.Logger
	reminders Reminders
	zone      *time.Location
}

// Work is called by the queue.
func (w *reminderWorker) Work(ctx context.Context, job *river.Job[store.ReminderJob]) error {
	now := time.Now()
	today := access.Today(now, w.zone)
	// All of them, even if one fails.
	err := errors.Join(w.reminders.Remind(ctx, today, now), w.reminders.RemindOfTasks(ctx, today, now), w.reminders.AdvanceReviews(ctx, today, now))
	if err != nil && !errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		w.logger.Warn("the reminders or the reviews could not go on. Trying again.", "attempt", job.Attempt, "error", err)
	}
	return err
}

// NextRetry is called by the queue.
func (w *reminderWorker) NextRetry(job *river.Job[store.ReminderJob]) time.Time {
	return time.Now().Add(pauseAfter(job.Attempt))
}

// checkpointWorker signs the log.
type checkpointWorker struct {
	river.WorkerDefaults[store.CheckpointJob]
	logger *slog.Logger
	log    Log
	signer *audit.Signer
}

// Timeout is longer than for the other jobs: a log with a million entries takes a while.
func (w *checkpointWorker) Timeout(*river.Job[store.CheckpointJob]) time.Duration {
	return store.CheckpointPatience
}

// Work is called by the queue.
func (w *checkpointWorker) Work(ctx context.Context, job *river.Job[store.CheckpointJob]) error {
	err := w.sign(ctx)
	switch {
	case errors.Is(err, audit.ErrBroken):
		w.logger.Error("the log of what happened was changed in the database. Nothing is signed any more.", "error", err)
		return river.JobCancel(err) // Another attempt finds the same. The next hour reports it again.
	case err != nil && !errors.Is(err, context.Canceled): // The portal stops, and does it again after the start.
		w.logger.Warn("the log of what happened could not be signed.", "attempt", job.Attempt, "error", err)
	}
	return err
}

// sign checks the whole log, and signs where it ends if something is new.
func (w *checkpointWorker) sign(ctx context.Context) error {
	var last audit.Checkpoint
	foreign := 0
	end, err := w.log.CheckLog(ctx, func(c audit.Checkpoint) error {
		own, err := w.signer.Check(c)
		if own {
			last = c
		} else {
			foreign++
		}
		return err
	}, nil)
	if err != nil {
		return err
	}
	if foreign > 0 && last.Position == 0 {
		// Only once, because now there will be an own one.
		w.logger.Warn("the log of what happened was signed with another key. If nobody has replaced the key of this installation, "+
			"somebody has changed the log.", "signatures", foreign)
	}
	if end.Position == last.Position {
		return nil
	}
	next := w.signer.Sign(end, time.Now())
	if err := w.log.AddCheckpoint(ctx, next); err != nil {
		return err
	}
	// Whoever keeps this line elsewhere can prove later that nobody has made a new chain. The previous position shows whether
	// signatures have disappeared: it is the position of the line before this one.
	w.logger.Info("the log of what happened is signed", "position", next.Position, "hash", hex.EncodeToString(next.Hash),
		"at", next.At.Format(time.RFC3339), "key", next.KeyID, "signature", hex.EncodeToString(next.Signature), "previous", last.Position)
	return nil
}
