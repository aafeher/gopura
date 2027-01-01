package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/generated"
)

var (
	// ErrNoReview means that there is no such review, or that the person has nothing to decide in it.
	ErrNoReview = errors.New("there is no such review")
	// ErrReviewDecided means that somebody was faster, or that the access has ended meanwhile.
	ErrReviewDecided = errors.New("there is nothing to decide about this access any more")
	// ErrReviewOpen means that the access to the application is being reviewed already.
	ErrReviewOpen = errors.New("there is a review already")
	// ErrNothingToReview means that nobody has access to the application.
	ErrNothingToReview = errors.New("nobody has access")
)

// What a message about a review can say.
const (
	NoticeReview         = "review"          // It has begun.
	NoticeReviewReminder = "review_reminder" // Something has been waiting for the person for some days.
	NoticeReviewWarning  = "review_warning"  // What still waits ends soon.
)

// What somebody decides about an access in a review.
const (
	ReviewKeep   = "keep"
	ReviewRemove = "remove"
)

// Review asks whether everybody who has access to an application still needs it.
type Review struct {
	access.Review
	ID, ApplicationID string
	ApplicationName   Texts
	Closed            bool
	// Owner is nil if the application has none, or if the owner cannot decide because they have left.
	Owner *PersonName
	// Items do not contain what has ended before anybody decided.
	Items []ReviewItem
}

// ReviewItem is one access in a review.
type ReviewItem struct {
	access.Request
	AssignmentID   string
	Person         PersonName
	RoleID         string
	RoleName       Texts
	Since, LastDay time.Time
	// Result is empty as long as nobody has decided. By is nil if nobody did so in time.
	Result    string
	By        *PersonName
	DecidedAt *time.Time
}

// undecided says whether any access is open.
func (r Review) undecided() bool {
	return slices.ContainsFunc(r.Items, func(item ReviewItem) bool { return item.Result == "" })
}

// concerns says whether somebody may decide about any access of the review, or could have.
func (r Review) concerns(personID string, administrator bool) bool {
	return slices.ContainsFunc(r.Items, func(item ReviewItem) bool {
		_, err := item.MayDecide(personID, administrator)
		return err == nil
	})
}

// Reviews returns the open reviews in which somebody may decide. What is due first is the first.
func (s *Store) Reviews(ctx context.Context, personID string, administrator bool, today time.Time) ([]Review, error) {
	params := generated.ReviewsParams{Today: today}
	if !administrator {
		params.PersonID = &personID
	}
	all, err := reviews(ctx, s.queries, params)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(review Review) bool { return !review.concerns(personID, administrator) }), nil
}

// ReviewOf returns one review in which somebody may decide, also if it is closed. The error is ErrNoReview.
func (s *Store) ReviewOf(ctx context.Context, personID string, administrator bool, id string, today time.Time) (Review, error) {
	review, err := oneReview(ctx, s.queries, id, today)
	if err == nil && !review.concerns(personID, administrator) {
		err = ErrNoReview
	}
	return review, err
}

func oneReview(ctx context.Context, queries *generated.Queries, id string, today time.Time) (Review, error) {
	found, err := reviews(ctx, queries, generated.ReviewsParams{OnlyID: &id, Today: today})
	if err == nil && len(found) == 0 {
		err = ErrNoReview
	}
	if err != nil {
		return Review{}, err
	}
	return found[0], nil
}

// reviews returns the open ones, or the one with this ID.
func reviews(ctx context.Context, queries *generated.Queries, params generated.ReviewsParams) ([]Review, error) {
	rows, err := queries.Reviews(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list the reviews: %w", err)
	}
	deputies, err := deputiesOn(ctx, queries, params.Today)
	if err != nil {
		return nil, err
	}
	found, ids, at := make([]Review, len(rows)), make([]string, len(rows)), map[string]int{}
	for i, row := range rows {
		ids[i], at[row.ID] = row.ID, i
		found[i] = Review{
			Review: access.Review{FirstDay: row.StartsOn, LastDay: row.DueOn, Reminded: row.Reminded, Warned: row.Warned},
			ID:     row.ID, ApplicationID: row.ApplicationID, ApplicationName: row.ApplicationName, Closed: row.ClosedAt != nil,
		}
		if row.OwnerActive {
			found[i].Owner = personName(row.OwnerID, row.OwnerName, row.OwnerUsername)
		}
	}
	items, err := queries.ReviewItems(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list what is reviewed: %w", err)
	}
	for _, row := range items {
		review := &found[at[row.ReviewID]]
		var owner *access.Person
		if review.Owner != nil {
			owner = &access.Person{ID: review.Owner.ID, Active: true}
		}
		review.Items = append(review.Items, ReviewItem{
			Request: access.ReviewOf(row.PersonID, owner, deputies), AssignmentID: row.AssignmentID,
			Person: PersonName{ID: row.PersonID, DisplayName: row.PersonName, Username: row.PersonUsername},
			RoleID: row.RoleID, RoleName: row.RoleName, Since: row.ValidFrom, LastDay: row.ValidUntil,
			Result: row.Result, By: personName(row.ReviewerID, row.ReviewerName, row.ReviewerUsername), DecidedAt: row.DecidedAt,
		})
	}
	return found, nil
}

// BeginReview asks about everybody who has access to an application, without waiting for the schedule. The errors are
// ErrNoApplication, ErrReviewOpen and ErrNothingToReview, also for a retired application.
func (s *Store) BeginReview(ctx context.Context, applicationID, actorID string, today, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.beginReview(ctx, tx, applicationID, &actorID, today, now)
	})
	if violates(err, "review_open") {
		return ErrReviewOpen
	}
	if err != nil {
		return fmt.Errorf("begin a review: %w", err)
	}
	return nil
}

func (s *Store) beginReview(ctx context.Context, tx pgx.Tx, applicationID string, actorID *string, today, now time.Time) error {
	queries := s.queries.WithTx(tx)
	application, err := queries.LockApplication(ctx, applicationID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNoApplication
	case err != nil:
		return err
	case application.Status != ApplicationActive && application.Connection != ConnectionManual:
		return ErrNothingToReview
	case actorID == nil && (application.NextReviewOn == nil || application.NextReviewOn.After(today)):
		return nil // Somebody has just changed the schedule.
	}
	lastDay := today.AddDate(0, 0, access.ReviewDays)
	id, err := queries.AddReview(ctx, generated.AddReviewParams{ApplicationID: applicationID, StartsOn: today, DueOn: lastDay, Now: now})
	if err != nil {
		return err
	}
	items, err := queries.AddReviewItems(ctx, generated.AddReviewItemsParams{ReviewID: id, ApplicationID: applicationID, Now: now})
	if err != nil {
		return err
	}
	if items == 0 {
		return ErrNothingToReview
	}
	if err := queries.PlanNextReview(ctx, generated.PlanNextReviewParams{ID: applicationID, Today: today}); err != nil {
		return err
	}
	if err := addEvent(ctx, queries, event{
		at: now, actorID: actorID, action: "application.review_begun", objectType: "application", objectID: applicationID,
		after: map[string]any{"review_id": id, "due_on": lastDay.Format(time.DateOnly)},
	}); err != nil {
		return err
	}
	review, err := oneReview(ctx, queries, id, today)
	if err != nil {
		return err
	}
	return s.tellReviewers(ctx, tx, NoticeReview, review, false)
}

// tellReviewers adds a message for everybody who has to decide about something that is open, and for their deputies. With
// "all" it is for everybody who may decide.
func (s *Store) tellReviewers(ctx context.Context, tx pgx.Tx, notice string, review Review, all bool) error {
	administrators, err := s.queries.WithTx(tx).AdministratorsBut(ctx, []string{})
	if err != nil {
		return fmt.Errorf("list the administrators: %w", err)
	}
	var people []string
	for _, item := range review.Items {
		if item.Result != "" {
			continue
		}
		decider := item.Decider()
		people = append(people, decider, item.Deputy())
		if all || decider == "" {
			for _, id := range administrators {
				if _, err := item.MayDecide(id, true); err == nil {
					people = append(people, id)
				}
			}
		}
	}
	slices.Sort(people)
	for _, id := range slices.Compact(people) {
		if id == "" {
			continue
		}
		if err := s.addJob(ctx, tx, ReviewNoticeJob{Notice: notice, ReviewID: review.ID, PersonID: id}); err != nil {
			return err
		}
	}
	return nil
}

// DecideReview keeps an access or ends it at once. The errors are ErrNoReview, also for somebody who has nothing to decide
// there, ErrReviewDecided and access.ErrSelfApproval.
func (s *Store) DecideReview(ctx context.Context, id, assignmentID, result, actorID string, today, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		// Another decision, or the end of the review, waits.
		if _, err := queries.LockReview(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return ErrNoReview
		} else if err != nil {
			return err
		}
		administrator, err := queries.IsAdministrator(ctx, actorID)
		if err != nil {
			return err
		}
		review, err := oneReview(ctx, queries, id, today)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(review.Items, func(item ReviewItem) bool { return item.AssignmentID == assignmentID })
		if at < 0 {
			if review.concerns(actorID, administrator) {
				return ErrReviewDecided
			}
			return ErrNoReview
		}
		item := &review.Items[at]
		inPlaceOf, err := item.MayDecide(actorID, administrator)
		switch {
		case errors.Is(err, access.ErrNotApprover):
			return ErrNoReview
		case err != nil:
			return err
		case review.Closed || item.Result != "":
			return ErrReviewDecided
		}
		item.Result = result
		if result == ReviewKeep {
			if _, err := queries.LockReviewed(ctx, assignmentID); errors.Is(err, pgx.ErrNoRows) {
				return ErrReviewDecided
			} else if err != nil {
				return err
			}
		}
		if err := queries.NoteReview(ctx, generated.NoteReviewParams{
			ReviewID: id, AssignmentID: assignmentID, Result: &result, ReviewerID: &actorID, Now: now,
		}); err != nil {
			return err
		}
		if result == ReviewKeep {
			err = noteConfirmed(ctx, queries, *item, inPlaceOf, actorID, now)
		} else {
			err = s.endReviewed(ctx, tx, assignmentID, inPlaceOf, actorID, now)
		}
		if err != nil || review.undecided() {
			return err
		}
		return closeReview(ctx, queries, review, now)
	})
	if err != nil {
		return fmt.Errorf("decide in a review: %w", err)
	}
	return nil
}

func noteConfirmed(ctx context.Context, queries *generated.Queries, item ReviewItem, inPlaceOf, actorID string, now time.Time) error {
	entry := event{
		at: now, actorID: &actorID, action: "access.confirmed", objectType: "assignment", objectID: item.AssignmentID,
		after: map[string]any{"person_id": item.Person.ID, "role_id": item.RoleID},
	}
	if inPlaceOf != "" {
		entry.after["in_place_of"] = inPlaceOf
	}
	return addEvent(ctx, queries, entry)
}

func (s *Store) endReviewed(ctx context.Context, tx pgx.Tx, assignmentID, inPlaceOf, actorID string, now time.Time) error {
	ended, err := s.queries.WithTx(tx).EndReviewed(ctx, generated.EndReviewedParams{ID: assignmentID, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrReviewDecided // It has just ended by itself.
	}
	if err != nil {
		return err
	}
	return s.passOnEnd(ctx, tx, endOf{ended.ID, ended.PersonID, ended.RoleID, "review", inPlaceOf}, &actorID, now)
}

// closeReview notes that nothing is open any more. That it was the last decision or the last day is in the entries before.
func closeReview(ctx context.Context, queries *generated.Queries, review Review, now time.Time) error {
	if err := queries.CloseReview(ctx, generated.CloseReviewParams{ID: review.ID, Now: now}); err != nil {
		return err
	}
	return addEvent(ctx, queries, event{
		at: now, action: "application.review_closed", objectType: "application", objectID: review.ApplicationID,
		after: map[string]any{"review_id": review.ID},
	})
}

// AdvanceReviews begins the reviews whose day has come, reminds and warns those who have to decide, and ends what nobody has
// confirmed in time. If one of them fails, the others go on all the same.
func (s *Store) AdvanceReviews(ctx context.Context, today, now time.Time) error {
	begin, err := s.queries.ReviewsToBegin(ctx, today)
	if err != nil {
		return fmt.Errorf("list the reviews that begin: %w", err)
	}
	var problems []error
	for _, id := range begin {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return s.beginReview(ctx, tx, id, nil, today, now) })
		if errors.Is(err, ErrNothingToReview) {
			err = s.queries.PlanNextReview(ctx, generated.PlanNextReviewParams{ID: id, Today: today})
		}
		if err != nil && !violates(err, "review_open") { // Somebody has just begun it.
			problems = append(problems, fmt.Errorf("begin the review of %s: %w", id, err))
		}
	}
	open, err := reviews(ctx, s.queries, generated.ReviewsParams{Today: today})
	if err != nil {
		return errors.Join(append(problems, err)...)
	}
	for _, review := range open {
		if review.undecided() && review.Step(today) == access.ReviewGoesOn {
			continue
		}
		for more := true; more; {
			err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
				more, err = s.advanceReview(ctx, tx, review.ID, today, now)
				return err
			})
			if err != nil {
				problems = append(problems, fmt.Errorf("go on with the review %s: %w", review.ID, err))
				break
			}
		}
	}
	return errors.Join(problems...)
}

// advanceReview does the next step of a review. It says whether there is more to end, because it ends only some at once.
func (s *Store) advanceReview(ctx context.Context, tx pgx.Tx, id string, today, now time.Time) (more bool, err error) {
	queries := s.queries.WithTx(tx)
	// Somebody can be deciding right now.
	if _, err := queries.LockReview(ctx, id); err != nil {
		return false, err
	}
	review, err := oneReview(ctx, queries, id, today)
	switch {
	case err != nil || review.Closed:
		return false, err
	case !review.undecided():
		return false, closeReview(ctx, queries, review, now) // The rest has ended by itself.
	}
	switch review.Step(today) {
	case access.ReviewReminds:
		if err := queries.NoteReviewReminder(ctx, generated.NoteReviewReminderParams{ID: id, Now: now}); err != nil {
			return false, err
		}
		return false, s.tellReviewers(ctx, tx, NoticeReviewReminder, review, false)
	case access.ReviewWarns:
		if err := queries.NoteReviewWarning(ctx, generated.NoteReviewWarningParams{ID: id, DueOn: review.LastDayAfterWarning(today), Now: now}); err != nil {
			return false, err
		}
		return false, s.tellReviewers(ctx, tx, NoticeReviewWarning, review, true)
	case access.ReviewEnds:
		return s.endUnconfirmed(ctx, tx, review, now)
	case access.ReviewGoesOn:
	}
	return false, nil
}

// endUnconfirmed ends what nobody has confirmed, and closes the review after the last one. What nobody could confirm stays,
// because nobody was warned: that is the access of the only administrator if there is no other owner.
func (s *Store) endUnconfirmed(ctx context.Context, tx pgx.Tx, review Review, now time.Time) (more bool, err error) {
	queries := s.queries.WithTx(tx)
	administrators, err := queries.AdministratorsBut(ctx, []string{})
	if err != nil {
		return false, err
	}
	var ids []string
	for _, item := range review.Items {
		if item.Result == "" && item.SomebodyMayDecide(administrators) {
			ids = append(ids, item.AssignmentID)
		}
	}
	if more = len(ids) > expireAtOnce; more {
		ids = ids[:expireAtOnce]
	}
	ended, err := queries.EndUnconfirmed(ctx, generated.EndUnconfirmedParams{Ids: ids, Now: now})
	if err != nil {
		return false, err
	}
	ids = ids[:0]
	for _, one := range ended {
		ids = append(ids, one.ID)
		if err := s.passOnEnd(ctx, tx, endOf{one.ID, one.PersonID, one.RoleID, "review", ""}, nil, now); err != nil {
			return false, err
		}
	}
	if err := queries.NoteUnconfirmed(ctx, generated.NoteUnconfirmedParams{ReviewID: review.ID, AssignmentIds: ids, Now: now}); err != nil || more {
		return more, err
	}
	return false, closeReview(ctx, queries, review, now)
}

// ReviewNotice is a message to one person about a review.
type ReviewNotice struct {
	Email string
	// Language is empty if the person has not chosen one.
	Language string
	Review   Review
}

// ReviewNotice returns what a message has to say. The second result is false if there is nothing to say any more: the person
// has left or has no address, or nothing in the review waits for them.
func (s *Store) ReviewNotice(ctx context.Context, job ReviewNoticeJob, today time.Time) (ReviewNotice, bool, error) {
	recipient, err := s.queries.Recipient(ctx, job.PersonID)
	if err != nil {
		return ReviewNotice{}, false, fmt.Errorf("read whom a message is for: %w", err)
	}
	administrator, err := s.queries.IsAdministrator(ctx, job.PersonID)
	if err != nil {
		return ReviewNotice{}, false, fmt.Errorf("read whether somebody is an administrator: %w", err)
	}
	review, err := oneReview(ctx, s.queries, job.ReviewID, today)
	if err != nil {
		return ReviewNotice{}, false, err
	}
	waits := slices.ContainsFunc(review.Items, func(item ReviewItem) bool {
		_, err := item.MayDecide(job.PersonID, administrator)
		return err == nil && item.Result == ""
	})
	if review.Closed || !waits || recipient.Email == nil || recipient.Status != StatusActive {
		return ReviewNotice{}, false, nil
	}
	return ReviewNotice{Email: *recipient.Email, Language: recipient.Locale, Review: review}, true, nil
}
