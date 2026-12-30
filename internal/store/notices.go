package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/aafeher/gopura/internal/store/generated"
)

// What a message can be about.
const (
	NoticeRequested = "requested" // For whoever has to decide.
	NoticeDecided   = "decided"   // For whoever has asked.
)

// mailQueue has workers of its own, so that a mail server that hangs does not hold up any access.
const mailQueue = "mail"

// NoticeJob tells one person by e-mail about a request. Like every job it names only IDs, and the message is written when it
// is sent.
type NoticeJob struct {
	Notice    string `json:"notice"`
	RequestID string `json:"request_id"`
	PersonID  string `json:"person_id"`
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
}

// Notice returns what a message has to say. The second result is false if there is nothing to say any more: the person has
// left or has no address, or the request no longer waits for them. If it waits for somebody else by now, they are told.
func (s *Store) Notice(ctx context.Context, job NoticeJob) (Notice, bool, error) {
	recipient, err := s.queries.Recipient(ctx, job.PersonID)
	if err != nil {
		return Notice{}, false, fmt.Errorf("read whom a message is for: %w", err)
	}
	request, err := oneRequest(ctx, s.queries, generated.AccessRequestsParams{OnlyID: &job.RequestID})
	if err != nil {
		return Notice{}, false, err
	}
	if job.Notice == NoticeRequested {
		administrator, err := s.queries.IsAdministrator(ctx, job.PersonID)
		if err != nil {
			return Notice{}, false, fmt.Errorf("read whether somebody is an administrator: %w", err)
		}
		if request.Status != RequestPending {
			return Notice{}, false, nil
		}
		if _, err := request.MayDecide(job.PersonID, administrator); err != nil {
			err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
				return s.tellDeciders(ctx, tx, request.ID, request.Decider(), request.RequesterID, request.SubjectID)
			})
			return Notice{}, false, err
		}
	}
	if recipient.Email == nil || recipient.Status != statusActive {
		return Notice{}, false, nil
	}
	return Notice{Email: *recipient.Email, Language: recipient.Locale, Request: request}, true, nil
}

// tellDeciders adds a message for the person who has to decide, or for every administrator if there is none.
func (s *Store) tellDeciders(ctx context.Context, tx pgx.Tx, requestID, decider string, concerned ...string) error {
	deciders := []string{decider}
	if decider == "" {
		var err error
		if deciders, err = s.queries.WithTx(tx).AdministratorsBut(ctx, concerned); err != nil {
			return fmt.Errorf("list the administrators: %w", err)
		}
	}
	for _, person := range deciders {
		if err := s.addJob(ctx, tx, NoticeJob{Notice: NoticeRequested, RequestID: requestID, PersonID: person}); err != nil {
			return err
		}
	}
	return nil
}
