package store

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/storetest"
)

const (
	taskState = "select concat_ws(' ', kind, status, done_by_id is not null) from work_item order by created_at, id"
	taskJobs  = `select concat_ws(' ', kind, args->>'notice', (select username from person where id::text = args->>'person_id')) from river_job order by 1`
	doneTask  = "update work_item set status = 'done', done_at = now(), done_by_id = (select id from person where username = 'jane') where status = 'open'"
)

// byHand is an application of Max without a sign-in engine, whose first role Jane has just approved for John.
func byHand(t *testing.T) (db storetest.Database, s *Store, jane, john, max, application string) {
	t.Helper()
	db, s, jane, john, max, request := asked(t)
	change(t, db, "update application set connection = 'manual', redirect_uris = '{}', keycloak_client_id = null, owner_id = $1", max)
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin); err != nil {
		t.Fatal(err)
	}
	return db, s, jane, john, max, list(t, db, "select id::text from application")
}

// joined adds one more person.
func joined(t *testing.T, db storetest.Database, name string) string {
	t.Helper()
	change(t, db, "insert into person (keycloak_user_id, username, display_name) values ('engine-' || $1::text, $1, $1)", name)
	return list(t, db, "select id::text from person where username = $1", name)
}

func tasksFor(t *testing.T, s *Store, person string, administrator bool) []Task {
	t.Helper()
	found, err := s.Tasks(t.Context(), person, administrator, today)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAnApplicationWithoutAConnection(t *testing.T) {
	db, s, admin, _ := staffed(t)
	wanted := wiki()
	wanted.Connection = ConnectionManual
	if _, err := s.AddApplication(t.Context(), wanted, admin, begin); !errors.Is(err, ErrRedirects) {
		t.Errorf("with redirect addresses: %v", err)
	}
	wanted.RedirectURIs = nil
	id, err := s.AddApplication(t.Context(), wanted, admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	if jobs := list(t, db, jobsForApplications); jobs != "" {
		t.Errorf("the engine hears of it: %s", jobs)
	}
	got := applicationOf(t, s, id)
	if got.Connection != ConnectionManual || !got.Ready {
		t.Errorf("application = %+v", got)
	}
	changed := wiki().ApplicationSettings
	if err := s.EditApplication(t.Context(), id, got.Version, changed, admin, begin); !errors.Is(err, ErrRedirects) {
		t.Errorf("redirect addresses later: %v", err)
	}
	if err := s.AddRole(t.Context(), id, NewRole{Key: "guest", RoleSettings: role("Guest")}, admin, begin); err != nil {
		t.Error(err)
	}
	if err := s.SetApplicationActive(t.Context(), id, false, admin, begin); err != nil {
		t.Error(err)
	}
	if err := s.CheckApplications(t.Context()); err != nil {
		t.Error(err)
	}
	if jobs := list(t, db, jobsForApplications); jobs != "" {
		t.Errorf("the engine hears of it: %s", jobs)
	}
	if _, applications, err := s.DriftScope(t.Context()); err != nil || len(applications) != 0 {
		t.Errorf("the engine is asked about %v, %v", applications, err)
	}
}

func TestOnlyWhomItConcernsDoesATask(t *testing.T) {
	db, s, jane, john, max, _ := byHand(t)
	ida := joined(t, db, "ida")
	task := tasksFor(t, s, max, false)
	if len(task) != 1 || !task[0].Gives || task[0].Person.ID != john {
		t.Fatalf("tasks = %+v", task)
	}
	for name, person := range map[string]string{"whom it is about": john, "somebody": ida} {
		if found := tasksFor(t, s, person, false); len(found) != 0 {
			t.Errorf("%s sees %+v", name, found)
		}
		if err := s.FinishTask(t.Context(), task[0].ID, person, today, begin); !errors.Is(err, ErrNoTask) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A work item for the engine is no task.
	if err := s.FinishTask(t.Context(), list(t, db, "select id::text from assignment"), jane, today, begin); !errors.Is(err, ErrNoTask) {
		t.Errorf("no task: %v", err)
	}
	if got := list(t, db, taskState); got != "manual_add open f" {
		t.Errorf("work items = %s", got)
	}

	// The deputy of the owner, but only in their time.
	if err := s.SetDeputy(t.Context(), max, ida, day(1), day(5), today, begin); err != nil {
		t.Fatal(err)
	}
	if found := tasksFor(t, s, ida, false); len(found) != 0 {
		t.Errorf("before the first day: %+v", found)
	}
	change(t, db, "update deputy set valid_from = valid_from - 1")
	if found := tasksFor(t, s, ida, false); len(found) != 1 {
		t.Errorf("the deputy sees %+v", found)
	}
	if found := tasksFor(t, s, jane, true); len(found) != 1 {
		t.Errorf("the administrator sees %+v", found)
	}
	change(t, db, "update portal_role set ended_at = now()")
	if err := s.FinishTask(t.Context(), task[0].ID, jane, today, begin); !errors.Is(err, ErrNoTask) {
		t.Errorf("a former administrator: %v", err)
	}
	if err := s.FinishTask(t.Context(), task[0].ID, ida, today, begin.Add(time.Hour)); err != nil {
		t.Error(err)
	}
	if got := list(t, db, taskState); got != "manual_add done t" {
		t.Errorf("work items = %s", got)
	}
}

func TestATaskIsDoneOnce(t *testing.T) {
	db, s, jane, john, max, application := byHand(t)
	if got := list(t, db, taskJobs); !strings.Contains(got, "task_notice tasks") || strings.Contains(got, "membership") {
		t.Errorf("jobs = %s", got)
	}
	status := func(want string) {
		t.Helper()
		held, err := s.AssignmentsOf(t.Context(), john)
		if err != nil || len(held) != 1 || held[0].Ready != (want == "ready") {
			t.Errorf("want %s, got %+v, %v", want, held, err)
		}
	}
	status("waits")
	id := tasksFor(t, s, max, false)[0].ID
	for range 2 { // A second click.
		if err := s.FinishTask(t.Context(), id, max, today, begin.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	status("ready")
	if err := s.FinishTask(t.Context(), id, jane, today, begin); !errors.Is(err, ErrTaskClosed) {
		t.Errorf("somebody was faster: %v", err)
	}
	if got := list(t, db, "select count(*)::text from audit_event where action = 'access.given'"); got != "1" {
		t.Errorf("entries = %s", got)
	}
	if entry := list(t, db, lastEntry); !strings.Contains(entry, "access.given assignment") || !strings.Contains(entry, john) {
		t.Errorf("entry = %s", entry)
	}
	if found := tasksFor(t, s, max, false); len(found) != 0 {
		t.Errorf("tasks = %+v", found)
	}
	if _, needed, err := s.TaskNotice(t.Context(), TaskNoticeJob{Notice: NoticeTasks, ApplicationID: application, PersonID: max}, today); needed || err != nil {
		t.Errorf("a message about nothing: %v, %v", needed, err)
	}
	// Without the log nothing is done.
	change(t, db, "update work_item set status = 'open', done_at = null, done_by_id = null")
	change(t, db, "revoke insert on audit_event from gopura_app")
	if err := s.FinishTask(t.Context(), id, max, today, begin); err == nil {
		t.Error("done without an entry")
	}
	if got := list(t, db, taskState); got != "manual_add open f" {
		t.Errorf("work items = %s", got)
	}
}

func TestTheEndOfAnAccessIsATaskToo(t *testing.T) {
	db, s, _, john, max, _ := byHand(t)
	// Nobody has given it yet. Whether somebody has begun is not known, so it has to be looked at.
	change(t, db, "delete from river_job")
	if err := s.Expire(t.Context(), today.AddDate(0, 0, 31), begin.AddDate(0, 0, 31)); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, taskState); got != "manual_add replaced f;manual_remove open f" {
		t.Errorf("work items = %s", got)
	}
	if got := list(t, db, taskJobs); got != "task_notice tasks" {
		t.Errorf("jobs = %s", got)
	}
	replaced := list(t, db, "select id::text from work_item where status = 'replaced'")
	if err := s.FinishTask(t.Context(), replaced, max, today, begin); !errors.Is(err, ErrTaskClosed) {
		t.Errorf("a task that is not wanted any more: %v", err)
	}
	tasks := tasksFor(t, s, max, false)
	if len(tasks) != 1 || tasks[0].Gives || tasks[0].Person.ID != john {
		t.Fatalf("tasks = %+v", tasks)
	}
	if err := s.FinishTask(t.Context(), tasks[0].ID, max, today, begin.AddDate(0, 0, 32)); err != nil {
		t.Fatal(err)
	}
	if entry := list(t, db, lastEntry); !strings.Contains(entry, "access.taken assignment") {
		t.Errorf("entry = %s", entry)
	}
}

func TestMoreTimeIsNoTask(t *testing.T) {
	db, s, jane, john, _, application := byHand(t)
	change(t, db, doneTask)
	longer := reader(t, s, application, john)
	longer.LastDay = today.AddDate(0, 0, 60)
	request, err := s.AddAccessRequest(t.Context(), longer, john, today, begin.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select count(*) || ' ' || count(ended_at) from assignment"); got != "2 1" {
		t.Errorf("assignments = %s", got)
	}
	if got := list(t, db, taskState); got != "manual_add done t" {
		t.Errorf("work items = %s", got)
	}
}

func TestWhoeverLeavesIsATaskForOthers(t *testing.T) {
	db, s, jane, john, _, _ := byHand(t)
	change(t, db, doneTask)
	if err := s.SetActive(t.Context(), john, false, jane, begin.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, taskState); got != "manual_add done t;manual_remove open f" {
		t.Errorf("work items = %s", got)
	}
}

func TestWhoIsToldAboutTasks(t *testing.T) {
	db, s, _, _, max, application := byHand(t)
	tell := func(notice, want string) {
		t.Helper()
		change(t, db, "delete from river_job")
		if err := s.TellDoers(t.Context(), TaskNoticeJob{Notice: notice, ApplicationID: application}, today); err != nil {
			t.Fatal(err)
		}
		if got := list(t, db, taskJobs); got != want {
			t.Errorf("jobs = %s, want %s", got, want)
		}
	}
	tell(NoticeTasks, "task_notice tasks max")
	tell(NoticeTaskReminder, "task_notice tasks_reminder jane;task_notice tasks_reminder max")
	if err := s.SetDeputy(t.Context(), max, joined(t, db, "ida"), today, day(5), today, begin); err != nil {
		t.Fatal(err)
	}
	tell(NoticeTasks, "task_notice tasks ida;task_notice tasks max")
	change(t, db, "update application set owner_id = null")
	tell(NoticeTasks, "task_notice tasks jane")

	change(t, db, "update person set email = 'max@example.org' where username = 'max'")
	change(t, db, "update application set owner_id = $1", max)
	notice, needed, err := s.TaskNotice(t.Context(), TaskNoticeJob{Notice: NoticeTasks, ApplicationID: application, PersonID: max}, today)
	if err != nil || !needed || len(notice.Open) != 1 || notice.Email != "max@example.org" || notice.ApplicationName["en"] != "Wiki" {
		t.Errorf("notice = %+v, %v, %v", notice, needed, err)
	}
}

func TestATaskThatWaitsIsRemindedOfOnce(t *testing.T) {
	db, s, _, _, _, _ := byHand(t)
	change(t, db, "delete from river_job")
	remind := func(waited time.Duration, want string) {
		t.Helper()
		if err := s.RemindOfTasks(t.Context(), today, begin.Add(waited)); err != nil {
			t.Fatal(err)
		}
		if got := list(t, db, taskJobs); got != want {
			t.Errorf("after %s: %s, want %s", waited, got, want)
		}
		change(t, db, "delete from river_job")
	}
	remind(access.RemindAfter-time.Minute, "")
	remind(access.RemindAfter, "task_notice tasks_reminder jane;task_notice tasks_reminder max")
	remind(2*access.RemindAfter, "")
}

func TestANewTaskIsToldAlthoughAnEarlierMessageIsOnItsWay(t *testing.T) {
	db, s, jane, john, _, _ := byHand(t)
	change(t, db, "update river_job set state = 'running', attempted_at = now(), attempted_by = '{x}' where kind = 'task_notice'")
	if err := s.SetActive(t.Context(), john, false, jane, begin.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select string_agg(state::text, ' ' order by id) from river_job where kind = 'task_notice'"); got != "running available" {
		t.Errorf("jobs = %s", got)
	}
}

func TestANewOwnerIsToldWhatWaits(t *testing.T) {
	db, s, jane, _, _, application := byHand(t)
	change(t, db, "delete from river_job")
	edit := func(owner *string, url string) {
		t.Helper()
		got := applicationOf(t, s, application)
		wanted := wiki().ApplicationSettings
		wanted.RedirectURIs, wanted.OwnerID, wanted.URL = nil, owner, url
		if err := s.EditApplication(t.Context(), application, got.Version, wanted, jane, begin.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	ida := joined(t, db, "ida")
	edit(&ida, "https://wiki.test/")
	if got := list(t, db, taskJobs); got != "task_notice tasks" {
		t.Errorf("jobs = %s", got)
	}
	change(t, db, "delete from river_job")
	edit(&ida, "https://other.test/")
	if got := list(t, db, taskJobs); got != "" {
		t.Errorf("nothing is new, but jobs = %s", got)
	}
}

func TestWhatSomebodyIsDoingIsNotRemindedOf(t *testing.T) {
	db, s, _, _, _, _ := byHand(t)
	change(t, db, "insert into work_item (assignment_id, kind, created_at) select assignment_id, 'manual_remove', created_at from work_item")
	conn := storetest.Connect(t, db.Owner)
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "select from work_item where kind = 'manual_add' for update"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemindOfTasks(t.Context(), today, begin.Add(access.RemindAfter)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select string_agg(kind, ' ') from work_item where reminded_at is not null"); got != "manual_remove" {
		t.Errorf("reminded of %s", got)
	}
}

func TestTwoClicksAtTheSameMoment(t *testing.T) {
	db, s, _, _, max, _ := byHand(t)
	id := tasksFor(t, s, max, false)[0].ID
	var clicks sync.WaitGroup
	for range 4 {
		clicks.Go(func() {
			if err := s.FinishTask(t.Context(), id, max, today, begin.Add(time.Hour)); err != nil {
				t.Error(err)
			}
		})
	}
	clicks.Wait()
	if got := list(t, db, "select count(*)::text from audit_event where action = 'access.given'"); got != "1" {
		t.Errorf("entries = %s", got)
	}
}

func TestAccessByHandOutlivesTheApplication(t *testing.T) {
	db, s, jane, john, _, application := byHand(t)
	if err := s.SetApplicationActive(t.Context(), application, false, jane, begin); err != nil {
		t.Fatal(err)
	}
	held, err := s.AssignmentsOf(t.Context(), john)
	if err != nil || len(held) != 1 || !held[0].Retired || !held[0].Manual {
		t.Errorf("held = %+v, %v", held, err)
	}
	// It is still real, so it is still reviewed.
	change(t, db, "update application set review_months = 3, next_review_on = $1", today)
	if err := s.AdvanceReviews(t.Context(), today, begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select count(*)::text from review_item"); got != "1" {
		t.Errorf("reviewed: %s", got)
	}
}

// own gives Max, who owns the application, a role there and ends it again, so that a task is open.
func own(t *testing.T, db storetest.Database, s *Store, jane, max, application string) Task {
	t.Helper()
	change(t, db, doneTask)
	request, err := s.AddAccessRequest(t.Context(), reader(t, s, application, max), max, today, begin.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	given := tasksFor(t, s, max, false)
	if len(given) != 1 || !given[0].Gives {
		t.Fatalf("tasks = %+v", given)
	}
	// Others have approved it, so there is nothing to gain from a false answer.
	if err := s.FinishTask(t.Context(), given[0].ID, max, today, begin.Add(time.Hour)); err != nil {
		t.Errorf("the beginning of their own access: %v", err)
	}
	change(t, db, "update assignment set ended_at = now(), end_reason = 'revoked' where person_id <> $1", max)
	change(t, db, "delete from river_job")
	if err := s.Expire(t.Context(), day(400), begin.AddDate(0, 0, 400)); err != nil {
		t.Fatal(err)
	}
	for _, task := range tasksFor(t, s, jane, true) {
		if !task.Gives && task.Person.ID == max {
			return task
		}
	}
	t.Fatal("there is no task")
	return Task{}
}

func TestNobodySaysThatTheirOwnAccessIsGone(t *testing.T) {
	db, s, jane, _, max, application := byHand(t)
	task := own(t, db, s, jane, max, application)
	if err := s.FinishTask(t.Context(), task.ID, max, today, begin); !errors.Is(err, access.ErrSelfApproval) {
		t.Errorf("the owner: %v", err)
	}
	change(t, db, "insert into portal_role (person_id, role) values ($1, 'administrator')", max)
	if found := tasksFor(t, s, max, true); len(found) != 0 {
		t.Errorf("they see %+v", found)
	}
	if err := s.FinishTask(t.Context(), task.ID, max, today, begin); !errors.Is(err, access.ErrSelfApproval) {
		t.Errorf("as an administrator: %v", err)
	}
	if got := list(t, db, "select count(*)::text from audit_event where action = 'access.taken'"); got != "0" {
		t.Errorf("entries = %s", got)
	}
	if err := s.FinishTask(t.Context(), task.ID, jane, today, begin.AddDate(0, 0, 400)); err != nil {
		t.Errorf("somebody else: %v", err)
	}
}

func TestWhoeverCanConfirmTheEndOfAnAccessIsTold(t *testing.T) {
	db, s, jane, _, max, application := byHand(t)
	task := own(t, db, s, jane, max, application)
	tell := func(item, want string) {
		t.Helper()
		change(t, db, "delete from river_job")
		if err := s.TellDoers(t.Context(), TaskNoticeJob{Notice: NoticeTasks, ApplicationID: application, WorkItemID: item}, today); err != nil {
			t.Fatal(err)
		}
		if got := list(t, db, taskJobs); got != want {
			t.Errorf("jobs = %s, want %s", got, want)
		}
	}
	both := "task_notice tasks jane;task_notice tasks max"
	tell(task.ID, both)
	tell("", both) // A new owner.
	other := list(t, db, "select id::text from work_item where kind = 'manual_add' order by created_at, id limit 1")
	tell(other, "task_notice tasks max")
	if err := s.SetDeputy(t.Context(), max, joined(t, db, "ida"), today, day(5), today, begin); err != nil {
		t.Fatal(err)
	}
	tell(task.ID, "task_notice tasks ida;task_notice tasks max")
}

func TestTheDeputyOfAnOwnerWhoHasLeftHasNoTasks(t *testing.T) {
	db, s, _, _, max, application := byHand(t)
	ida := joined(t, db, "ida")
	if err := s.SetDeputy(t.Context(), max, ida, today, day(5), today, begin); err != nil {
		t.Fatal(err)
	}
	task := tasksFor(t, s, ida, false)
	if len(task) != 1 {
		t.Fatalf("tasks = %+v", task)
	}
	// Without the end of the deputy, which deactivating brings too.
	change(t, db, "update person set status = 'left', former_status = 'active' where id = $1", max)
	if found := tasksFor(t, s, ida, false); len(found) != 0 {
		t.Errorf("the deputy sees %+v", found)
	}
	if err := s.FinishTask(t.Context(), task[0].ID, ida, today, begin); !errors.Is(err, ErrNoTask) {
		t.Errorf("the deputy: %v", err)
	}
	change(t, db, "delete from river_job")
	if err := s.TellDoers(t.Context(), TaskNoticeJob{Notice: NoticeTasks, ApplicationID: application}, today); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, taskJobs); got != "task_notice tasks jane" {
		t.Errorf("jobs = %s", got)
	}
}
