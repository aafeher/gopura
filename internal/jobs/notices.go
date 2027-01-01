package jobs

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/mail"
	"github.com/aafeher/gopura/internal/store"
)

// A mail server that refuses an address will do so again, so it is asked less and less often.
const longestPauseOfMail = time.Hour

// noticeWorker tells people by e-mail about a request.
type noticeWorker struct {
	river.WorkerDefaults[store.NoticeJob]
	logger  *slog.Logger
	notices Notices
	mail    Mail
	// zone says which day it is for the organization.
	zone *time.Location
}

// Work is called by the queue.
func (w *noticeWorker) Work(ctx context.Context, job *river.Job[store.NoticeJob]) error {
	err := w.tell(ctx, job.Args)
	warnNotSent(w.logger, job.JobRow, err, "notice", job.Args.Notice, "request", job.Args.RequestID, "person", job.Args.PersonID)
	return err
}

func warnNotSent(logger *slog.Logger, job *rivertype.JobRow, err error, about ...any) {
	if err == nil || errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		return
	}
	text := "a message could not be sent. Trying again for about three days."
	if job.Attempt >= job.MaxAttempts {
		text = "a message could not be sent, and it is given up."
	}
	logger.Warn(text, append(about, "attempt", job.Attempt, "error", err)...)
}

func (w *noticeWorker) tell(ctx context.Context, job store.NoticeJob) error {
	notice, needed, err := w.notices.Notice(ctx, job, access.Today(time.Now(), w.zone))
	if err != nil || !needed {
		return err
	}
	request := notice.Request
	text, path := job.Notice, "/approvals/"+request.ID
	if job.Notice == store.NoticeDecided {
		text, path = "approved", "/access"
		if request.Status == store.RequestRejected {
			text = "rejected"
		}
	}
	if job.Notice == store.NoticeRequested && notice.For != nil {
		text = "deputy"
	}
	id := job.Notice + "." + job.RequestID + "." + job.PersonID
	if job.Step > 1 {
		// Somebody can have to decide twice.
		id += "." + strconv.Itoa(int(job.Step))
	}
	language := w.mail.Language(notice.Language)
	instead := ""
	if notice.For != nil {
		instead = notice.For.DisplayName
	}
	return w.mail.Send(ctx, mail.Message{
		ID: id, To: notice.Email, Language: language, Text: text, Path: path,
		// Neither the reason nor the comment: they are personal, and a message passes through other hands.
		Values: map[string]string{
			"person": request.Subject.DisplayName, "date": request.LastDay.Format(time.DateOnly),
			"application": nameIn(w.mail, request.ApplicationName, language), "role": nameIn(w.mail, request.RoleName, language), "instead": instead,
		},
	})
}

// nameIn returns a name in the language of the message, otherwise in the one of the installation. A name that was entered
// when that was another language may have neither, so any is better than none.
func nameIn(mail Mail, texts store.Texts, language string) string {
	for _, tag := range append([]string{language, mail.Language("")}, slices.Sorted(maps.Keys(texts))...) {
		if texts[tag] != "" {
			return texts[tag]
		}
	}
	return ""
}

// Timeout is called by the queue. A message has more time than other jobs.
func (*noticeWorker) Timeout(*river.Job[store.NoticeJob]) time.Duration {
	return mail.Patience + 10*time.Second
}

// NextRetry is called by the queue.
func (w *noticeWorker) NextRetry(job *river.Job[store.NoticeJob]) time.Time {
	return nextMail(job.Attempt)
}

func nextMail(attempt int) time.Time {
	return time.Now().Add(min(time.Second<<min(max(attempt-1, 0), 12), longestPauseOfMail))
}

// reviewNoticeWorker tells people by e-mail about a review.
type reviewNoticeWorker struct {
	river.WorkerDefaults[store.ReviewNoticeJob]
	logger  *slog.Logger
	notices Notices
	mail    Mail
	zone    *time.Location
}

// Work is called by the queue.
func (w *reviewNoticeWorker) Work(ctx context.Context, job *river.Job[store.ReviewNoticeJob]) error {
	err := w.tell(ctx, job.Args)
	warnNotSent(w.logger, job.JobRow, err, "notice", job.Args.Notice, "review", job.Args.ReviewID, "person", job.Args.PersonID)
	return err
}

func (w *reviewNoticeWorker) tell(ctx context.Context, job store.ReviewNoticeJob) error {
	notice, needed, err := w.notices.ReviewNotice(ctx, job, access.Today(time.Now(), w.zone))
	if err != nil || !needed {
		return err
	}
	language := w.mail.Language(notice.Language)
	return w.mail.Send(ctx, mail.Message{
		ID: job.Notice + "." + job.ReviewID + "." + job.PersonID, To: notice.Email, Language: language,
		Text: job.Notice, Path: "/reviews/" + job.ReviewID,
		// Who has which access is nothing for a message.
		Values: map[string]string{
			"application": nameIn(w.mail, notice.Review.ApplicationName, language), "date": notice.Review.LastDay.Format(time.DateOnly),
		},
	})
}

// Timeout is called by the queue.
func (*reviewNoticeWorker) Timeout(*river.Job[store.ReviewNoticeJob]) time.Duration {
	return mail.Patience + 10*time.Second
}

// NextRetry is called by the queue.
func (*reviewNoticeWorker) NextRetry(job *river.Job[store.ReviewNoticeJob]) time.Time {
	return nextMail(job.Attempt)
}

// taskNoticeWorker tells people by e-mail that there are tasks for them.
type taskNoticeWorker struct {
	river.WorkerDefaults[store.TaskNoticeJob]
	logger  *slog.Logger
	notices Notices
	mail    Mail
	zone    *time.Location
}

// Work is called by the queue.
func (w *taskNoticeWorker) Work(ctx context.Context, job *river.Job[store.TaskNoticeJob]) error {
	err := w.tell(ctx, job.ID, job.Args)
	warnNotSent(w.logger, job.JobRow, err, "notice", job.Args.Notice, "application", job.Args.ApplicationID, "person", job.Args.PersonID)
	return err
}

func (w *taskNoticeWorker) tell(ctx context.Context, id int64, job store.TaskNoticeJob) error {
	today := access.Today(time.Now(), w.zone)
	if job.PersonID == "" {
		return w.notices.TellDoers(ctx, job, today)
	}
	told := map[string]bool{}
	for {
		notice, needed, err := w.notices.TaskNotice(ctx, job, today)
		if err != nil || !needed {
			return err
		}
		news := slices.DeleteFunc(slices.Clone(notice.Open), func(task string) bool { return told[task] })
		if len(news) == 0 {
			return nil
		}
		language := w.mail.Language(notice.Language)
		if err := w.mail.Send(ctx, mail.Message{
			// The same person can get this message again later.
			ID: job.Notice + "." + strconv.FormatInt(id, 10) + "." + strconv.Itoa(len(told)), To: notice.Email, Language: language, Text: job.Notice, Path: "/tasks",
			Values: map[string]string{
				"application": nameIn(w.mail, notice.ApplicationName, language), "count": strconv.Itoa(len(notice.Open)),
			},
		}); err != nil {
			return err
		}
		// Meanwhile there may be another one. Its own message was not added, because this one is still running.
		for _, task := range news {
			told[task] = true
		}
	}
}

// Timeout is called by the queue. There can be a second message.
func (*taskNoticeWorker) Timeout(*river.Job[store.TaskNoticeJob]) time.Duration {
	return 2*mail.Patience + 10*time.Second
}

// NextRetry is called by the queue.
func (*taskNoticeWorker) NextRetry(job *river.Job[store.TaskNoticeJob]) time.Time {
	return nextMail(job.Attempt)
}
