// Package access holds the rules about who may get access, who decides about it, and until when it lasts. It knows no HTTP,
// no SQL and no sign-in engine: whoever asks brings everything that a rule needs.
package access

import (
	"errors"
	"slices"
	"time"
)

var (
	// ErrNotRequestable means that nobody can ask for this role, or that its application is retired.
	ErrNotRequestable = errors.New("the role cannot be requested")
	// ErrExcluded means that the person has another role that nobody may have together with this one.
	ErrExcluded = errors.New("the person has a role that excludes this one")
	// ErrOver means that the last day has passed.
	ErrOver = errors.New("the last day has passed")
	// ErrTooLong means that the last day is later than the role allows.
	ErrTooLong = errors.New("the time is longer than the role allows")
	// ErrNobodyDecides means that there is nobody but the person themselves who could decide.
	ErrNobodyDecides = errors.New("nobody could decide about this request")
	// ErrSelfApproval means that somebody wants to decide about their own access.
	ErrSelfApproval = errors.New("nobody decides about their own access")
	// ErrStepDecided means that somebody has seen an earlier step.
	ErrStepDecided = errors.New("somebody has decided about this step already")
	// ErrNotApprover means that somebody else decides.
	ErrNotApprover = errors.New("somebody else decides about this request")
	// ErrNotFresh means that the role is critical, and that the last sign-in is too long ago to approve it.
	ErrNotFresh = errors.New("the last sign-in is too long ago for a critical role")
)

// Who decides about a request for a role.
const (
	// ApproverManager is the manager of whoever would get the role.
	ApproverManager = "manager"
	// ApproverOwner is the owner of the application.
	ApproverOwner = "application_owner"
	// ApproverPerson is one person, always the same.
	ApproverPerson = "person"
)

// LongestDays is how long an access can last if the role has no limit. A later day is a typing error.
const LongestDays = 3650

// Person is somebody who may have to decide.
type Person struct {
	ID string
	// Active is false for somebody who has not signed in yet or has left.
	Active bool
}

// Request is a request for a role in one of its steps, with everybody who could decide about it then.
type Request struct {
	// RequesterID asks, SubjectID would get the role.
	RequesterID, SubjectID string
	// ApproverKind is one of the constants.
	ApproverKind string
	// Each of them is nil if there is none.
	Manager, Owner, Chosen *Person
	// Deputies says who takes the place of whom today. They are all here.
	Deputies map[string]string
	// PassedOn says that nobody has decided for PassOnAfter, so the owner of the application may too.
	PassedOn bool
}

// Nobody waits for ever for a decision: whoever has to decide is reminded, and later others are asked too.
const (
	RemindAfter = 3 * 24 * time.Hour
	PassOnAfter = 7 * 24 * time.Hour
)

// concerns says whether the request is about somebody's own access.
func (r Request) concerns(id string) bool { return id == r.RequesterID || id == r.SubjectID }

// Decider returns the ID of the person who has to decide. If the one whom the role names cannot, it is the owner of the
// application. If that one cannot either, it is empty, and the administrators decide.
func (r Request) Decider() string {
	first := map[string]*Person{ApproverManager: r.Manager, ApproverOwner: r.Owner, ApproverPerson: r.Chosen}[r.ApproverKind]
	for _, person := range []*Person{first, r.Owner} {
		if person != nil && person.Active && !r.concerns(person.ID) {
			return person.ID
		}
	}
	return ""
}

// Deputy returns the ID of the person who may decide today in the place of the one who has to. It is empty if there is none,
// or if the request is about the access of that person. Then nobody else takes the place: a deputy has no deputy.
func (r Request) Deputy() string {
	decider := r.Decider()
	if deputy := r.Deputies[decider]; decider != "" && !r.concerns(deputy) {
		return deputy
	}
	return ""
}

// SecondOwner returns the ID of the owner of the application if they may decide in the place of the one who has to, because
// that person has not done so for too long. Otherwise it is empty, also if the owner is the deputy and may decide anyway.
func (r Request) SecondOwner() string {
	decider := r.Decider()
	if !r.PassedOn || decider == "" || r.Owner == nil || !r.Owner.Active || r.Owner.ID == decider || r.Owner.ID == r.Deputy() || r.concerns(r.Owner.ID) {
		return ""
	}
	return r.Owner.ID
}

// MayDecide says whether somebody may approve or reject the request. The deputy, an administrator and the
// SecondOwner may do so in place of the person who has to decide. The log has to say that, and inPlaceOf is the ID of that
// person. The errors are ErrSelfApproval and ErrNotApprover.
func (r Request) MayDecide(id string, administrator bool) (inPlaceOf string, err error) {
	decider := r.Decider()
	switch {
	case r.concerns(id):
		return "", ErrSelfApproval
	case id != "" && id == decider:
		return "", nil
	case administrator, id != "" && (id == r.Deputy() || id == r.SecondOwner()):
		return decider, nil
	}
	return "", ErrNotApprover
}

// SomebodyMayDecide says whether there is anybody who could decide. These are all administrators.
func (r Request) SomebodyMayDecide(administrators []string) bool {
	return r.Decider() != "" || slices.ContainsFunc(administrators, func(id string) bool { return !r.concerns(id) })
}

// ReviewOf is the question whether somebody keeps a role. The owner of the application decides, and who may do so in their
// place is the same as for a request.
func ReviewOf(subjectID string, owner *Person, deputies map[string]string) Request {
	return Request{RequesterID: subjectID, SubjectID: subjectID, ApproverKind: ApproverOwner, Owner: owner, Deputies: deputies}
}

// How long a review lasts, in days. Whoever does not decide is reminded, and before the end everybody who could decide is
// warned.
const (
	ReviewDays       = 21
	remindReviewDays = 7
	warnReviewDays   = 3
)

// Review is a review that is under way. The days are those of Today.
type Review struct {
	FirstDay, LastDay time.Time
	Reminded, Warned  bool
}

// ReviewStep is what has to happen with a review now.
type ReviewStep int

// The steps of a review.
const (
	ReviewGoesOn ReviewStep = iota
	ReviewReminds
	ReviewWarns
	ReviewEnds
)

// Step says what has to happen on a day. A review never ends without a warning, even if the portal was off for weeks.
func (r Review) Step(today time.Time) ReviewStep {
	switch {
	case r.Warned && today.After(r.LastDay):
		return ReviewEnds
	case !r.Warned && !today.Before(r.LastDay.AddDate(0, 0, -warnReviewDays)):
		return ReviewWarns
	case !r.Warned && !r.Reminded && !today.Before(r.FirstDay.AddDate(0, 0, remindReviewDays)):
		return ReviewReminds
	}
	return ReviewGoesOn
}

// LastDayAfterWarning is the last day of a review if the warning goes out today. It can be later than planned, so that there
// is time left.
func (r Review) LastDayAfterWarning(today time.Time) time.Time {
	if earliest := today.AddDate(0, 0, warnReviewDays); earliest.After(r.LastDay) {
		return earliest
	}
	return r.LastDay
}

// FreshFor is how long after a sign-in somebody can approve a request for a critical role, or choose a deputy, who could.
const FreshFor = 5 * time.Minute

// Fresh says whether somebody has proved who they are a moment ago. A time in the future comes from a clock that was wrong.
// The clock of the sign-in engine may only be a little ahead.
func Fresh(signedInAt, now time.Time) bool {
	age := now.Sub(signedInAt)
	return age <= FreshFor && age >= -time.Minute
}

// Wish is a new request, before it is accepted.
type Wish struct {
	// Steps are the same request in each of its steps, one after the other. There is at least one.
	Steps []Request
	// Requestable says whether people can ask for the role now.
	Requestable bool
	// Excluded says whether the person has a role that nobody may have together with this one.
	Excluded bool
	// MaxDays is the longest time for the role. It is nil if there is no limit.
	MaxDays *int32
	// Today and LastDay are days, see Today.
	Today, LastDay time.Time
	// OtherAdministrator says whether there is an administrator whose own access this is not.
	OtherAdministrator bool
}

// Check says whether the request is accepted. The errors are ErrNotRequestable, ErrExcluded, ErrOver, ErrTooLong and
// ErrNobodyDecides.
func (w Wish) Check() error {
	switch {
	case !w.Requestable:
		return ErrNotRequestable
	case w.Excluded:
		return ErrExcluded
	case w.LastDay.Before(w.Today):
		return ErrOver
	case w.LastDay.After(LatestDay(w.Today, w.MaxDays)):
		return ErrTooLong
	case len(w.Steps) == 0:
		return ErrNobodyDecides
	}
	// Otherwise it would wait for ever in a later step.
	for _, step := range w.Steps {
		if step.Decider() == "" && !w.OtherAdministrator {
			return ErrNobodyDecides
		}
	}
	return nil
}

// FirstDay is the earliest last day that somebody can ask for today. Whoever has the role already can only ask for more.
func FirstDay(today time.Time, heldUntil *time.Time) time.Time {
	// An access that is over can still be there for a moment.
	if heldUntil == nil || heldUntil.Before(today) {
		return today
	}
	return heldUntil.AddDate(0, 0, 1)
}

// LatestDay is the latest day that somebody can ask for today.
func LatestDay(today time.Time, maxDays *int32) time.Time {
	days := LongestDays
	if maxDays != nil {
		days = int(*maxDays)
	}
	return today.AddDate(0, 0, days)
}

// Today returns the day that it is in a time zone. A day has no time and no zone: it is the midnight of that day in UTC.
func Today(now time.Time, zone *time.Location) time.Time {
	year, month, day := now.In(zone).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// DayStart returns the moment at which a day of the calendar begins in a zone.
func DayStart(day time.Time, zone *time.Location) time.Time {
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone)
	if start.Day() != day.Day() {
		// In some zones the clock is put forward at midnight. The day then begins at that moment.
		_, start = start.ZoneBounds()
	}
	return start
}
