package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/generated"
)

// Remind sends a reminder to those who have not decided for access.RemindAfter, and passes on what nobody has decided about
// for access.PassOnAfter: then the owner of the application may decide too, and that person and the administrators are told.
// Both happen once in each step.
func (s *Store) Remind(ctx context.Context, today, now time.Time) error {
	requests, err := accessRequests(ctx, s.queries, generated.AccessRequestsParams{OnlyPending: true})
	if err != nil {
		return err
	}
	for _, request := range requests {
		if remind, passOn := due(request, now); !remind && !passOn {
			continue
		}
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return s.remind(ctx, tx, request.ID, today, now) }); err != nil {
			return fmt.Errorf("remind of a request: %w", err)
		}
	}
	return nil
}

func due(request AccessRequest, now time.Time) (remind, passOn bool) {
	waited := now.Sub(request.WaitsSince)
	return !request.Reminded && waited >= access.RemindAfter, !request.PassedOn && waited >= access.PassOnAfter
}

func (s *Store) remind(ctx context.Context, tx pgx.Tx, id string, today, now time.Time) error {
	queries := s.queries.WithTx(tx)
	// Somebody can be deciding right now.
	if _, err := queries.LockAccessRequest(ctx, id); err != nil {
		return err
	}
	request, err := openRequest(ctx, queries, generated.AccessRequestsParams{OnlyID: &id}, today)
	if err != nil {
		return err
	}
	remind, passOn := due(request, now)
	if request.Status != RequestPending {
		return nil
	}
	if remind {
		if err := queries.NoteReminder(ctx, generated.NoteReminderParams{RequestID: id, Position: request.Step, Now: now}); err != nil {
			return err
		}
		if err := s.tellDeciders(ctx, tx, NoticeReminder, id, request.Step, request.Request); err != nil {
			return err
		}
	}
	// If the administrators have to decide, there is nobody else.
	if !passOn || request.Decider() == "" {
		return nil
	}
	return s.passOn(ctx, tx, request, now)
}

// passOn asks others too. If there are none, nothing happens, and the next run looks again.
func (s *Store) passOn(ctx context.Context, tx pgx.Tx, request AccessRequest, now time.Time) error {
	queries := s.queries.WithTx(tx)
	request.PassedOn = true
	// Whoever had to decide and the deputy have the reminder.
	but, owner := []string{request.RequesterID, request.SubjectID}, request.SecondOwner()
	for _, id := range []string{request.Decider(), request.Deputy(), owner} {
		if id != "" {
			but = append(but, id)
		}
	}
	others, err := queries.AdministratorsBut(ctx, but)
	if err != nil {
		return err
	}
	if owner != "" {
		others = append(others, owner)
	}
	if len(others) == 0 {
		return nil
	}
	if err := queries.NoteOthersAsked(ctx, generated.NoteOthersAskedParams{RequestID: request.ID, Position: request.Step, Now: now}); err != nil {
		return err
	}
	entry := event{
		at: now, action: "request.passed_on", objectType: "access_request", objectID: request.ID,
		after: map[string]any{"subject_id": request.SubjectID, "role_id": request.RoleID},
	}
	if request.Steps > 1 {
		entry.after["step"] = request.Step
	}
	if err := addEvent(ctx, queries, entry); err != nil {
		return err
	}
	for _, person := range others {
		if err := s.addJob(ctx, tx, NoticeJob{Notice: NoticePassedOn, RequestID: request.ID, PersonID: person, Step: request.Step}); err != nil {
			return err
		}
	}
	return nil
}
