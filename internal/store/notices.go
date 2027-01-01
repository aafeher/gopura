package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/generated"
)

// What a message can be about.
const (
	NoticeRequested = "requested" // For whoever has to decide.
	NoticeDecided   = "decided"   // For whoever has asked.
	NoticeReminder  = "reminder"  // For whoever has to decide, and has not for some days.
	NoticePassedOn  = "passed_on" // For those who are asked because nobody else decides.
)

// mailQueue has workers of its own, so that a mail server that hangs does not hold up any access.
const mailQueue = "mail"

// NoticeJob tells one person by e-mail about a request. Like every job it names only IDs, and the message is written when it
// is sent.
type NoticeJob struct {
	Notice    string `json:"notice"`
	RequestID string `json:"request_id"`
	PersonID  string `json:"person_id"`
	// Step is the one that waits for the person. It is missing in a message about the end of a request, and in the jobs of
	// 0.1.0.
	Step int32 `json:"step,omitempty"`
}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (NoticeJob) Kind() string { return "notice" }

// InsertOpts makes the job last for about three days, with the pauses that the worker makes. Later nobody needs the message:
// the portal shows the same. Nobody is told the same twice.
func (NoticeJob) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: mailQueue, MaxAttempts: 84, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// Notice is a message to one person about a request.
type Notice struct {
	Email string
	// Language is empty if the person has not chosen one.
	Language string
	Request  AccessRequest
	// For is the person in whose place the recipient decides as a deputy, otherwise nil.
	For *PersonName
}

// Notice returns what a message has to say. The second result is false if there is nothing to say any more: the person has
// left or has no address, the step is decided, or the request no longer waits for them. If it waits for somebody else by now,
// they are told.
func (s *Store) Notice(ctx context.Context, job NoticeJob, today time.Time) (Notice, bool, error) {
	recipient, err := s.queries.Recipient(ctx, job.PersonID)
	if err != nil {
		return Notice{}, false, fmt.Errorf("read whom a message is for: %w", err)
	}
	request, err := openRequest(ctx, s.queries, generated.AccessRequestsParams{OnlyID: &job.RequestID}, today)
	if err != nil {
		return Notice{}, false, err
	}
	if job.Notice != NoticeDecided {
		administrator, err := s.queries.IsAdministrator(ctx, job.PersonID)
		if err != nil {
			return Notice{}, false, fmt.Errorf("read whether somebody is an administrator: %w", err)
		}
		// Whoever has to decide about the next step has a message of their own.
		if request.Status != RequestPending || job.Step != 0 && job.Step != request.Step {
			return Notice{}, false, nil
		}
		if _, err := request.MayDecide(job.PersonID, administrator); err != nil {
			err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
				return s.tellInstead(ctx, tx, job.Notice, request)
			})
			return Notice{}, false, err
		}
	}
	if recipient.Email == nil || recipient.Status != StatusActive {
		return Notice{}, false, nil
	}
	notice := Notice{Email: *recipient.Email, Language: recipient.Locale, Request: request}
	if request.Status == RequestPending && request.Deputy() == job.PersonID {
		notice.For = request.WaitsFor
	}
	return notice, true, nil
}

// tellInstead adds the message for those whom it concerns by now.
func (s *Store) tellInstead(ctx context.Context, tx pgx.Tx, notice string, request AccessRequest) error {
	if notice != NoticePassedOn {
		return s.tellDeciders(ctx, tx, notice, request.ID, request.Step, request.Request)
	}
	// Whoever has to decide knows it already.
	if owner := request.SecondOwner(); owner != "" {
		return s.addJob(ctx, tx, NoticeJob{Notice: notice, RequestID: request.ID, PersonID: owner, Step: request.Step})
	}
	return nil
}

// tellDeciders adds a message for the person who has to decide and for their deputy, or for every administrator if there is
// nobody.
func (s *Store) tellDeciders(ctx context.Context, tx pgx.Tx, notice, requestID string, step int32, request access.Request) error {
	deciders := []string{request.Decider()}
	if deciders[0] == "" {
		var err error
		if deciders, err = s.queries.WithTx(tx).AdministratorsBut(ctx, []string{request.RequesterID, request.SubjectID}); err != nil {
			return fmt.Errorf("list the administrators: %w", err)
		}
	}
	if deputy := request.Deputy(); deputy != "" {
		deciders = append(deciders, deputy)
	}
	for _, person := range deciders {
		if err := s.addJob(ctx, tx, NoticeJob{Notice: notice, RequestID: requestID, PersonID: person, Step: step}); err != nil {
			return err
		}
	}
	return nil
}
