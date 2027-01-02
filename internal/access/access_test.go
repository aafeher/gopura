package access

import (
	"errors"
	"testing"
	"time"
)

func active(id string) *Person { return &Person{ID: id, Active: true} }
func absent(id string) *Person { return &Person{ID: id} }

// request is one of Anna, whose manager is Max. Olga is responsible for the application, and Paul was chosen.
func request(kind string) Request {
	return Request{
		RequesterID: "anna", SubjectID: "anna", ApproverKind: kind,
		Manager: active("max"), Owner: active("olga"), Chosen: active("paul"),
	}
}

func TestNobodyDecidesAboutTheirOwnAccess(t *testing.T) {
	for _, kind := range []string{ApproverManager, ApproverOwner, ApproverPerson} {
		own := request(kind)
		own.Manager, own.Owner, own.Chosen = active("anna"), active("anna"), active("anna")
		if decider := own.Decider(); decider != "" {
			t.Errorf("%s: %q decides", kind, decider)
		}
		for _, administrator := range []bool{false, true} {
			if _, err := own.MayDecide("anna", administrator); !errors.Is(err, ErrSelfApproval) {
				t.Errorf("%s, administrator %v: %v, want ErrSelfApproval", kind, administrator, err)
			}
		}
	}
	// Whoever asks for somebody else does not decide either.
	other := request(ApproverManager)
	other.RequesterID = "max"
	if _, err := other.MayDecide("max", true); !errors.Is(err, ErrSelfApproval) {
		t.Errorf("the requester: %v, want ErrSelfApproval", err)
	}
	if _, err := other.MayDecide("anna", true); !errors.Is(err, ErrSelfApproval) {
		t.Errorf("the subject: %v, want ErrSelfApproval", err)
	}
	if decider := other.Decider(); decider != "olga" {
		t.Errorf("%q decides, want the owner", decider)
	}
}

func TestNoStepIsSkipped(t *testing.T) {
	for name, c := range map[string]struct {
		kind   string
		change func(*Request)
		want   string
	}{
		"manager":                       {ApproverManager, func(*Request) {}, "max"},
		"owner":                         {ApproverOwner, func(*Request) {}, "olga"},
		"chosen":                        {ApproverPerson, func(*Request) {}, "paul"},
		"no manager":                    {ApproverManager, func(r *Request) { r.Manager = nil }, "olga"},
		"manager has left":              {ApproverManager, func(r *Request) { r.Manager = absent("max") }, "olga"},
		"chosen has left":               {ApproverPerson, func(r *Request) { r.Chosen = absent("paul") }, "olga"},
		"chosen asks":                   {ApproverPerson, func(r *Request) { r.RequesterID, r.SubjectID = "paul", "paul" }, "olga"},
		"no manager, no owner":          {ApproverManager, func(r *Request) { r.Manager, r.Owner = nil, nil }, ""},
		"no manager, owner has left":    {ApproverManager, func(r *Request) { r.Manager, r.Owner = nil, absent("olga") }, ""},
		"no manager, owner asks":        {ApproverManager, func(r *Request) { r.Manager, r.RequesterID, r.SubjectID = nil, "olga", "olga" }, ""},
		"owner has left":                {ApproverOwner, func(r *Request) { r.Owner = absent("olga") }, ""},
		"a kind that nobody knows":      {"anybody", func(*Request) {}, "olga"},
		"the owner is also the manager": {ApproverManager, func(r *Request) { r.Manager = active("olga") }, "olga"},
	} {
		r := request(c.kind)
		c.change(&r)
		if got := r.Decider(); got != c.want {
			t.Errorf("%s: %q decides, want %q", name, got, c.want)
		}
	}
}

func TestTheOwnerDecidesTooOnceARequestIsPassedOn(t *testing.T) {
	r := request(ApproverManager)
	if _, err := r.MayDecide("olga", false); !errors.Is(err, ErrNotApprover) {
		t.Errorf("too early: %v, want ErrNotApprover", err)
	}
	r.PassedOn = true
	if instead, err := r.MayDecide("olga", false); err != nil || instead != "max" {
		t.Errorf("the owner: in place of %q, %v, want of max", instead, err)
	}
	if instead, err := r.MayDecide("max", false); err != nil || instead != "" {
		t.Errorf("the manager: in place of %q, %v", instead, err)
	}
	for _, id := range []string{"paul", ""} {
		if _, err := r.MayDecide(id, false); !errors.Is(err, ErrNotApprover) {
			t.Errorf("%q: %v, want ErrNotApprover", id, err)
		}
	}
	r.Owner = &Person{ID: "olga"}
	if _, err := r.MayDecide("olga", false); !errors.Is(err, ErrNotApprover) {
		t.Errorf("an owner who has left: %v, want ErrNotApprover", err)
	}
	// Nobody approves their own access, however long it waits.
	r.Owner = active("anna")
	if _, err := r.MayDecide("anna", false); !errors.Is(err, ErrSelfApproval) || r.SecondOwner() != "" {
		t.Errorf("the subject: %v, want ErrSelfApproval", err)
	}
}

func TestADeputyDecidesInThePlaceOfSomebody(t *testing.T) {
	r := request(ApproverManager)
	// The owner has a deputy too, but it is not their turn. And a deputy has no deputy.
	r.Deputies = map[string]string{"max": "dora", "olga": "otto", "dora": "karl"}
	for _, id := range []string{"otto", "karl", "olga", ""} {
		if _, err := r.MayDecide(id, false); !errors.Is(err, ErrNotApprover) {
			t.Errorf("%q: %v, want ErrNotApprover", id, err)
		}
	}
	for id, want := range map[string]string{"dora": "max", "max": ""} {
		if instead, err := r.MayDecide(id, false); err != nil || instead != want {
			t.Errorf("%s: in place of %q, %v, want %q", id, instead, err, want)
		}
	}
	// Nobody approves their own access, not even as a deputy.
	r.Deputies = map[string]string{"max": "anna"}
	if _, err := r.MayDecide("anna", false); !errors.Is(err, ErrSelfApproval) {
		t.Errorf("the subject: %v, want ErrSelfApproval", err)
	}
	if deputy := r.Deputy(); deputy != "" {
		t.Errorf("%q is the deputy", deputy)
	}
	// If the administrators decide, nobody takes their place.
	r.Manager, r.Owner, r.Deputies = nil, nil, map[string]string{"": "dora"}
	if _, err := r.MayDecide("dora", false); !errors.Is(err, ErrNotApprover) {
		t.Errorf("the deputy of nobody: %v, want ErrNotApprover", err)
	}
}

func TestWhoMayDecide(t *testing.T) {
	r := request(ApproverManager)
	for _, id := range []string{"olga", "paul", "somebody", ""} {
		if _, err := r.MayDecide(id, false); !errors.Is(err, ErrNotApprover) {
			t.Errorf("%q: %v, want ErrNotApprover", id, err)
		}
	}
	for _, administrator := range []bool{false, true} {
		if instead, err := r.MayDecide("max", administrator); err != nil || instead != "" {
			t.Errorf("the manager: in place of %q, %v", instead, err)
		}
	}
	if instead, err := r.MayDecide("root", true); err != nil || instead != "max" {
		t.Errorf("an administrator: in place of %q, %v, want of max", instead, err)
	}

	r.Manager, r.Owner = nil, nil
	if instead, err := r.MayDecide("root", true); err != nil || instead != "" {
		t.Errorf("an administrator whose turn it is: in place of %q, %v", instead, err)
	}
	// An empty ID is nobody, even if it equals "the administrators decide".
	if _, err := r.MayDecide("", false); !errors.Is(err, ErrNotApprover) {
		t.Errorf("nobody: %v, want ErrNotApprover", err)
	}
}

func day(text string) time.Time {
	parsed, err := time.Parse(time.DateOnly, text)
	if err != nil {
		panic(err)
	}
	return parsed
}

func TestWhatCanBeRequested(t *testing.T) {
	alone := func(w *Wish) {
		w.Steps[0].Manager, w.Steps[0].Owner, w.OtherAdministrator = nil, nil, false
	}
	for name, c := range map[string]struct {
		change func(*Wish)
		want   error
	}{
		"closed role":    {func(w *Wish) { w.Requestable = false }, ErrNotRequestable},
		"yesterday":      {func(w *Wish) { w.LastDay = day("2027-02-27") }, ErrOver},
		"a day too long": {func(w *Wish) { w.LastDay = day("2027-03-31") }, ErrTooLong},
		"typing error":   {func(w *Wish) { w.MaxDays, w.LastDay = nil, day("2072-03-30") }, ErrTooLong},
		"nobody decides": {alone, ErrNobodyDecides},
		// Otherwise the request would wait for ever once the first step is done.
		"nobody decides later": {func(w *Wish) {
			later := request(ApproverOwner)
			later.Owner = absent("olga")
			w.Steps, w.OtherAdministrator = append(w.Steps, later), false
		}, ErrNobodyDecides},
		"excluded":         {func(w *Wish) { w.Excluded = true }, ErrExcluded},
		"no step":          {func(w *Wish) { w.Steps = nil }, ErrNobodyDecides},
		"two steps":        {func(w *Wish) { w.Steps, w.OtherAdministrator = append(w.Steps, request(ApproverOwner)), false }, nil},
		"today":            {func(w *Wish) { w.LastDay = w.Today }, nil},
		"the longest time": {func(*Wish) {}, nil},
		"no limit":         {func(w *Wish) { w.MaxDays, w.LastDay = nil, day("2036-01-01") }, nil},
		"administrators":   {func(w *Wish) { alone(w); w.OtherAdministrator = true }, nil},
		"only the manager": {func(w *Wish) { w.Steps[0].Owner, w.OtherAdministrator = nil, false }, nil},
	} {
		w := Wish{
			Steps: []Request{request(ApproverManager)}, Requestable: true, MaxDays: new(int32(30)), OtherAdministrator: true,
			Today: day("2027-02-28"), LastDay: day("2027-03-30"),
		}
		c.change(&w)
		if err := w.Check(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestASignInIsFreshForAMoment(t *testing.T) {
	now := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name       string
		signedInAt time.Time
		want       bool
	}{
		{"never", time.Time{}, false},
		{"a second too long ago", now.Add(-FreshFor - time.Second), false},
		{"just in time", now.Add(-FreshFor), true},
		{"now", now, true},
		{"by a clock that is a little ahead", now.Add(time.Minute), true},
		{"in the future", now.Add(time.Minute + time.Second), false},
	} {
		if got := Fresh(test.signedInAt, now); got != test.want {
			t.Errorf("%s: %v", test.name, got)
		}
	}
}

func TestTheDayDependsOnTheTimeZone(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
	for name, want := range map[string]string{"UTC": "2026-12-31", "Europe/Budapest": "2027-01-01", "America/New_York": "2026-12-31"} {
		zone, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := Today(now, zone); !got.Equal(day(want)) {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

func TestWhoeverHasARoleCanOnlyAskForMore(t *testing.T) {
	today := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	tests := map[string]struct {
		held *time.Time
		want string
	}{
		"nothing yet":        {nil, "2027-01-04"},
		"held for longer":    {new(today.AddDate(0, 0, 10)), "2027-01-15"},
		"until today":        {new(today), "2027-01-05"},
		"over but not ended": {new(today.AddDate(0, 0, -3)), "2027-01-04"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := FirstDay(today, test.held).Format(time.DateOnly); got != test.want {
				t.Errorf("first day = %s, want %s", got, test.want)
			}
		})
	}
}

func TestNobodyReviewsTheirOwnAccess(t *testing.T) {
	deputies := map[string]string{"olga": "anna"}
	if _, err := ReviewOf("olga", active("olga"), deputies).MayDecide("olga", true); !errors.Is(err, ErrSelfApproval) {
		t.Errorf("the owner: %v, want ErrSelfApproval", err)
	}
	if _, err := ReviewOf("anna", active("olga"), deputies).MayDecide("anna", false); !errors.Is(err, ErrSelfApproval) {
		t.Errorf("the deputy: %v, want ErrSelfApproval", err)
	}
	if _, err := ReviewOf("max", active("olga"), deputies).MayDecide("paul", false); !errors.Is(err, ErrNotApprover) {
		t.Errorf("somebody else: %v, want ErrNotApprover", err)
	}
	for id, want := range map[string]string{"olga": "", "anna": "olga"} {
		if inPlaceOf, err := ReviewOf("max", active("olga"), deputies).MayDecide(id, false); err != nil || inPlaceOf != want {
			t.Errorf("%s decides in place of %q, %v, want %q", id, inPlaceOf, err, want)
		}
	}
}

func TestSomebodyMayDecideAboutAReview(t *testing.T) {
	owner := &Person{ID: "olga", Active: true}
	for name, test := range map[string]struct {
		owner          *Person
		administrators []string
		want           bool
	}{
		"nobody at all":                         {nil, nil, false},
		"only the person who has the role":      {nil, []string{"jane"}, false},
		"the owner":                             {owner, nil, true},
		"another administrator":                 {nil, []string{"jane", "adam"}, true},
		"the owner has it, and nobody else can": {&Person{ID: "jane", Active: true}, []string{"jane"}, false},
	} {
		if got := ReviewOf("jane", test.owner, nil).SomebodyMayDecide(test.administrators); got != test.want {
			t.Errorf("%s: %t, want %t", name, got, test.want)
		}
	}
}

func TestTheStepsOfAReview(t *testing.T) {
	first := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	day := func(number int) time.Time { return first.AddDate(0, 0, number) }
	review := func(reminded, warned bool) Review {
		return Review{FirstDay: first, LastDay: day(ReviewDays), Reminded: reminded, Warned: warned}
	}
	for name, c := range map[string]struct {
		review Review
		today  int
		want   ReviewStep
	}{
		"begins":                        {review(false, false), 0, ReviewGoesOn},
		"before the reminder":           {review(false, false), 6, ReviewGoesOn},
		"reminder":                      {review(false, false), 7, ReviewReminds},
		"only once":                     {review(true, false), 17, ReviewGoesOn},
		"warning":                       {review(true, false), 18, ReviewWarns},
		"never the reminder after it":   {review(false, true), 18, ReviewGoesOn},
		"the last day":                  {review(true, true), 21, ReviewGoesOn},
		"over":                          {review(true, true), 22, ReviewEnds},
		"over, but nobody was warned":   {review(true, false), 40, ReviewWarns},
		"over, and nobody heard of it":  {review(false, false), 40, ReviewWarns},
		"over long ago, with a warning": {review(false, true), 40, ReviewEnds},
	} {
		if got := c.review.Step(day(c.today)); got != c.want {
			t.Errorf("%s: step %d, want %d", name, got, c.want)
		}
	}
	for today, want := range map[int]int{18: 21, 19: 22, 40: 43} {
		if got := review(true, false).LastDayAfterWarning(day(today)); !got.Equal(day(want)) {
			t.Errorf("warned on day %d: until %s, want day %d", today, got, want)
		}
	}
}
