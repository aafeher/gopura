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
	if err != nil && !errors.Is(err, context.Canceled) { // The portal stops, and does it again after the start.
		text := "a message could not be sent. Trying again for about three days."
		if job.Attempt >= job.MaxAttempts {
			text = "a message could not be sent, and it is given up."
		}
		w.logger.Warn(text, "notice", job.Args.Notice, "request", job.Args.RequestID, "person", job.Args.PersonID, "attempt", job.Attempt, "error", err)
	}
	return err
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
			"application": w.name(request.ApplicationName, language), "role": w.name(request.RoleName, language), "instead": instead,
		},
	})
}

// name returns a name in the language of the message, otherwise in the one of the installation. A name that was entered
// when that was another language may have neither, so any is better than none.
func (w *noticeWorker) name(texts store.Texts, language string) string {
	for _, tag := range append([]string{language, w.mail.Language("")}, slices.Sorted(maps.Keys(texts))...) {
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
	return time.Now().Add(min(time.Second<<min(max(job.Attempt-1, 0), 12), longestPauseOfMail))
}
