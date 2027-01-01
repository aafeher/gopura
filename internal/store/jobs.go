package store

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

// How long a job may take. One that was running when the portal was killed starts again soon after that time.
const (
	jobTimeout  = 30 * time.Second
	rescueAfter = 2 * jobTimeout
)

// CheckpointPatience is how long the check of the whole log may take.
const CheckpointPatience = 10 * time.Minute

// DriftPatience is how long it may take to look at every account in the sign-in engine.
const DriftPatience = 30 * time.Minute

// AccountJob brings the account of a person in the sign-in engine to what the portal says. It holds no wish of its own:
// whoever does it reads the person, so the order of several jobs does not matter.
type AccountJob struct {
	PersonID string `json:"person_id"`
}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (AccountJob) Kind() string { return "account" }

// InsertOpts makes the job last until it succeeds.
func (AccountJob) InsertOpts() river.InsertOpts { return untilItSucceeds }

// ApplicationJob brings an application in the sign-in engine to what the portal says. It holds no wish of its own either.
type ApplicationJob struct {
	ApplicationID string `json:"application_id"`
}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (ApplicationJob) Kind() string { return "application" }

// InsertOpts makes the job last until it succeeds.
func (ApplicationJob) InsertOpts() river.InsertOpts { return untilItSucceeds }

// MembershipJob brings a role of a person in the sign-in engine to what the portal says. It holds no wish of its own either.
type MembershipJob struct {
	PersonID string `json:"person_id"`
	RoleID   string `json:"role_id"`
}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (MembershipJob) Kind() string { return "membership" }

// InsertOpts makes the job last until it succeeds.
func (MembershipJob) InsertOpts() river.InsertOpts { return untilItSucceeds }

// ExpiryJob ends what has expired.
type ExpiryJob struct{}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (ExpiryJob) Kind() string { return "expiry" }

// InsertOpts makes the job last until it succeeds, and no second one is added meanwhile. What a running one misses waits for
// the next quarter of an hour.
func (ExpiryJob) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: untilItSucceeds.MaxAttempts, UniqueOpts: onlyOne.UniqueOpts}
}

// ReminderJob reminds those who have to decide, and passes on what nobody decides about.
type ReminderJob struct{}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (ReminderJob) Kind() string { return "reminder" }

// InsertOpts lets a job that fails go after a few attempts. The next hour brings another one.
func (ReminderJob) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5, UniqueOpts: onlyOne.UniqueOpts}
}

// ReviewNoticeJob tells one person by e-mail about a review. Like every job it names only IDs, and the message is written when
// it is sent.
type ReviewNoticeJob struct {
	Notice   string `json:"notice"`
	ReviewID string `json:"review_id"`
	PersonID string `json:"person_id"`
}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (ReviewNoticeJob) Kind() string { return "review_notice" }

// InsertOpts is the same as for a message about a request.
func (ReviewNoticeJob) InsertOpts() river.InsertOpts { return NoticeJob{}.InsertOpts() }

// DriftCheckJob compares what is approved with what the sign-in engine gives.
type DriftCheckJob struct{}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (DriftCheckJob) Kind() string { return "drift_check" }

// InsertOpts makes the job last until it succeeds, and no second one is added meanwhile.
func (DriftCheckJob) InsertOpts() river.InsertOpts { return ExpiryJob{}.InsertOpts() }

// DriftJob takes a role from an account that has it without an approval.
type DriftJob struct {
	DriftID string `json:"drift_id"`
}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (DriftJob) Kind() string { return "drift" }

// InsertOpts makes the job last until it succeeds.
func (DriftJob) InsertOpts() river.InsertOpts { return untilItSucceeds }

// DriftNoticeJob tells an administrator by e-mail that a check has found something new.
type DriftNoticeJob struct {
	CheckID  string `json:"check_id"`
	PersonID string `json:"person_id"`
}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (DriftNoticeJob) Kind() string { return "drift_notice" }

// InsertOpts is the same as for a message about a request.
func (DriftNoticeJob) InsertOpts() river.InsertOpts { return NoticeJob{}.InsertOpts() }

// CheckpointJob checks and signs what is new in the log.
type CheckpointJob struct{}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (CheckpointJob) Kind() string { return "checkpoint" }

// InsertOpts lets a job that fails go after a few attempts. The next hour brings another one.
func (CheckpointJob) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5, UniqueOpts: onlyOne.UniqueOpts}
}

// quarterly is at every quarter of an hour. In every time zone a day ends at one of them.
type quarterly struct{}

// Next is called by the queue.
func (quarterly) Next(now time.Time) time.Time {
	return now.Truncate(15 * time.Minute).Add(15 * time.Minute)
}

// With a pause of 5 minutes this is more than 3 months.
var untilItSucceeds = river.InsertOpts{MaxAttempts: math.MaxInt16}

// onlyOne adds no job if another one that was added this way still waits. A job that is running counts too: it looks once
// more when it is done.
var onlyOne = river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
	rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled,
}}}

func (s *Store) addJob(ctx context.Context, tx pgx.Tx, job river.JobArgs) error {
	if _, err := s.jobs.InsertTx(ctx, tx, job, nil); err != nil {
		return fmt.Errorf("add a job: %w", err)
	}
	return nil
}

// Work does the jobs in the background until the context ends. Wait returns when the last one has stopped. It waits only
// briefly: if the database hangs, the queue would keep the process, and a job that is cut off starts again later.
func (s *Store) Work(ctx context.Context, logger *slog.Logger, workers *river.Workers) (wait func(), err error) {
	client, err := river.NewClient(riverpgxv5.New(s.pool), &river.Config{
		Logger:  slog.New(warnings{logger.Handler()}),
		Queues:  map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 4}, mailQueue: {MaxWorkers: 2}},
		Workers: workers,
		// At the start too: the portal may have been down for days.
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(quarterly{}, func() (river.JobArgs, *river.InsertOpts) { return ExpiryJob{}, nil }, &river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) { return CheckpointJob{}, nil }, &river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) { return ReminderJob{}, nil }, &river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour), func() (river.JobArgs, *river.InsertOpts) { return DriftCheckJob{}, nil }, &river.PeriodicJobOpts{RunOnStart: true}),
		},
		JobTimeout:           jobTimeout,
		RescueStuckJobsAfter: rescueAfter,
		ErrorHandler:         panics{logger},
		// Only the owner of the tables may do that, and the portal is not.
		ReindexerSchedule: river.NeverSchedule(),
	})
	if err == nil {
		err = client.Start(ctx)
	}
	if ctx.Err() != nil {
		// Asked to stop while starting.
		return func() {}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("start the job queue: %w", err)
	}
	stopped := client.Stopped()
	return func() {
		<-ctx.Done()
		select {
		case <-stopped:
		case <-time.After(closeTimeout):
		}
	}, nil
}

// panics reports a mistake in a job, which the queue itself hardly mentions. The job is repeated like after an error.
type panics struct{ logger *slog.Logger }

// HandleError is called by the queue. The job has written the warning already.
func (panics) HandleError(context.Context, *rivertype.JobRow, error) *river.ErrorHandlerResult {
	return nil
}

// HandlePanic is called by the queue.
func (p panics) HandlePanic(_ context.Context, job *rivertype.JobRow, value any, trace string) *river.ErrorHandlerResult {
	p.logger.Error("a job has panicked", "job", job.ID, "kind", job.Kind, "panic", value, "trace", trace)
	return nil
}

// warnings leaves out what the queue tells about its daily life.
type warnings struct{ slog.Handler }

// Enabled is called by the logger.
func (w warnings) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn && w.Handler.Enabled(ctx, level)
}

// WithAttrs is called by the logger.
func (w warnings) WithAttrs(attrs []slog.Attr) slog.Handler {
	return warnings{w.Handler.WithAttrs(attrs)}
}

// WithGroup is called by the logger.
func (w warnings) WithGroup(name string) slog.Handler { return warnings{w.Handler.WithGroup(name)} }
