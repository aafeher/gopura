package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/generated"
)

// How an application learns who may use it.
const (
	ConnectionOIDC = "oidc"
	ConnectionSAML = "saml"
	// ConnectionManual means that somebody sets the access up there by hand.
	ConnectionManual = "manual"
)

var (
	// ErrNoTask means that there is no such task, or that it is nothing for this person.
	ErrNoTask = errors.New("there is no such task")
	// ErrTaskClosed means that somebody else has done it, or that something else is wanted by now.
	ErrTaskClosed = errors.New("the task is closed")
)

// What a message about tasks can say.
const (
	NoticeTasks        = "tasks"          // There is something new to do.
	NoticeTaskReminder = "tasks_reminder" // Something has been waiting for some days.
)

// Task is something that a person has to do in an application, because the portal cannot.
type Task struct {
	ID string
	// Gives says that the person gets the role there. Otherwise it is taken away.
	Gives           bool
	Since           time.Time
	Person          PersonName
	RoleID          string
	RoleName        Texts
	ApplicationID   string
	ApplicationName Texts
	URL             string
}

// TaskNoticeJob tells one person by e-mail that there are tasks in an application. Without a person it finds out first who has
// to know it. Several tasks that come together are one message.
type TaskNoticeJob struct {
	Notice        string `json:"notice"`
	ApplicationID string `json:"application_id"`
	PersonID      string `json:"person_id,omitempty"`
	// WorkItemID is the new task, as long as there is no person. With it no two of these jobs are the same: one that runs already
	// may have looked too early, and changes of access would wait for each other.
	WorkItemID string `json:"work_item_id,omitempty"`
}

// Kind is the name of the job in the queue. It must not change while there are open jobs.
func (TaskNoticeJob) Kind() string { return "task_notice" }

// InsertOpts is the same as for a message about a request, but the same message can be needed again later.
func (TaskNoticeJob) InsertOpts() river.InsertOpts {
	options := NoticeJob{}.InsertOpts()
	options.UniqueOpts = onlyOne.UniqueOpts
	return options
}

// passOnAccess makes an access true in the application too, or its end: with a job for the sign-in engine, or with a task for a
// person. Extended says that somebody had the role until now, and keeps it.
func (s *Store) passOnAccess(ctx context.Context, tx pgx.Tx, assignmentID, personID, roleID string, gives, extended bool, now time.Time) error {
	queries := s.queries.WithTx(tx)
	how, err := queries.ConnectionOfRole(ctx, roleID)
	if err != nil {
		return err
	}
	item := generated.AddWorkItemParams{AssignmentID: assignmentID, Kind: leaves, Now: now}
	if how.Connection != ConnectionManual {
		if gives {
			item.Kind = joins
		}
		if _, err := queries.AddWorkItem(ctx, item); err != nil {
			return err
		}
		return s.addJob(ctx, tx, MembershipJob{PersonID: personID, RoleID: roleID})
	}
	if extended {
		return nil // It is there already, or the earlier task still waits.
	}
	// Nobody knows whether an open one was done without a word, so the new one is there in any case.
	if err := queries.ReplaceTasks(ctx, generated.ReplaceTasksParams{PersonID: personID, RoleID: roleID, Now: now}); err != nil {
		return err
	}
	item.Kind = "manual_remove"
	if gives {
		item.Kind = "manual_add"
	}
	id, err := queries.AddWorkItem(ctx, item)
	if err != nil {
		return err
	}
	return s.addJob(ctx, tx, TaskNoticeJob{Notice: NoticeTasks, ApplicationID: how.ApplicationID, WorkItemID: id})
}

// TellDoers adds a message about new tasks for everybody who has to do them.
func (s *Store) TellDoers(ctx context.Context, job TaskNoticeJob, today time.Time) error {
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.tellDoers(ctx, tx, job, today)
	}); err != nil {
		return fmt.Errorf("tell who has tasks: %w", err)
	}
	return nil
}

// tellDoers adds a message for those who have to do the tasks in an application: its owner and the deputy, or every
// administrator if there is nobody, or nobody who may say that it is done. A reminder is for all of them.
func (s *Store) tellDoers(ctx context.Context, tx pgx.Tx, job TaskNoticeJob, today time.Time) error {
	queries := s.queries.WithTx(tx)
	doers, err := queries.TaskDoers(ctx, generated.TaskDoersParams{ApplicationID: job.ApplicationID, Today: today})
	if err != nil {
		return err
	}
	everybody := len(doers) == 0 || job.Notice == NoticeTaskReminder
	if !everybody {
		which := generated.NeedsSomebodyElseParams{ApplicationID: job.ApplicationID, Doers: doers}
		if job.WorkItemID != "" {
			which.OnlyID = &job.WorkItemID
		}
		if everybody, err = queries.NeedsSomebodyElse(ctx, which); err != nil {
			return err
		}
	}
	if everybody {
		administrators, err := queries.AdministratorsBut(ctx, append([]string{}, doers...))
		if err != nil {
			return err
		}
		doers = append(doers, administrators...)
	}
	for _, id := range doers {
		if err := s.addJob(ctx, tx, TaskNoticeJob{Notice: job.Notice, ApplicationID: job.ApplicationID, PersonID: id}); err != nil {
			return err
		}
	}
	return nil
}

// Tasks returns what somebody can do in the applications: everything for an administrator, and otherwise what belongs to the
// applications that they own, or whose owner they are the deputy of today. That their own access is gone is for somebody else to
// say. What waits longest is the first.
func (s *Store) Tasks(ctx context.Context, personID string, administrator bool, today time.Time) ([]Task, error) {
	rows, err := s.queries.Tasks(ctx, tasksOf(personID, administrator, today))
	if err != nil {
		return nil, fmt.Errorf("list the tasks: %w", err)
	}
	tasks := make([]Task, 0, len(rows))
	for _, row := range rows {
		if !row.Gives && row.PersonID == personID {
			continue
		}
		tasks = append(tasks, Task{
			ID: row.ID, Gives: row.Gives, Since: row.CreatedAt,
			Person: PersonName{ID: row.PersonID, DisplayName: row.PersonName, Username: row.PersonUsername},
			RoleID: row.RoleID, RoleName: row.RoleName, ApplicationID: row.ApplicationID, ApplicationName: row.ApplicationName, URL: row.ApplicationUrl,
		})
	}
	return tasks, nil
}

func tasksOf(personID string, administrator bool, today time.Time) generated.TasksParams {
	params := generated.TasksParams{Today: today}
	if !administrator {
		params.DoerID = &personID
	}
	return params
}

// FinishTask notes that somebody has done a task. The errors are ErrNoTask, ErrTaskClosed and
// access.ErrSelfApproval.
func (s *Store) FinishTask(ctx context.Context, id, actorID string, today, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		administrator, err := queries.IsAdministrator(ctx, actorID)
		if err != nil {
			return err
		}
		if err := queries.LockTask(ctx, id); err != nil {
			return err
		}
		params := tasksOf(actorID, administrator, today)
		params.OnlyID = &id
		found, err := queries.Tasks(ctx, params)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return ErrNoTask
		}
		task := found[0]
		// Others have approved what begins. If it only seems to end, nobody would notice that the access is still there.
		if !task.Gives && task.PersonID == actorID {
			return access.ErrSelfApproval
		}
		if equal(task.DoneByID, &actorID) {
			return nil // A second click.
		}
		done, err := queries.FinishTask(ctx, generated.FinishTaskParams{ID: id, ActorID: &actorID, Now: now})
		if err != nil {
			return err
		}
		if done == 0 {
			return ErrTaskClosed
		}
		action := "access.taken"
		if task.Gives {
			action = "access.given"
		}
		return addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: action, objectType: "assignment", objectID: task.AssignmentID,
			after: map[string]any{"person_id": task.PersonID, "role_id": task.RoleID},
		})
	})
	if err != nil {
		return fmt.Errorf("finish a task: %w", err)
	}
	return nil
}

// RemindOfTasks reminds those who have to do what has been waiting for access.RemindAfter, and tells the administrators.
func (s *Store) RemindOfTasks(ctx context.Context, today, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		applications, err := s.queries.WithTx(tx).TasksToRemindOf(ctx, generated.TasksToRemindOfParams{Since: now.Add(-access.RemindAfter), Now: now})
		if err != nil {
			return err
		}
		slices.Sort(applications)
		for _, id := range slices.Compact(applications) {
			if err := s.tellDoers(ctx, tx, TaskNoticeJob{Notice: NoticeTaskReminder, ApplicationID: id}, today); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("remind of tasks: %w", err)
	}
	return nil
}

// TaskNotice is a message to one person about the tasks in an application.
type TaskNotice struct {
	Email string
	// Language is empty if the person has not chosen one.
	Language        string
	ApplicationName Texts
	// Open are the tasks that wait.
	Open []string
}

// TaskNotice returns what a message has to say. The second result is false if there is nothing to say any more: the person has
// left or has no address, or nothing in the application waits for them.
func (s *Store) TaskNotice(ctx context.Context, job TaskNoticeJob, today time.Time) (TaskNotice, bool, error) {
	recipient, err := s.queries.Recipient(ctx, job.PersonID)
	if err != nil {
		return TaskNotice{}, false, fmt.Errorf("read whom a message is for: %w", err)
	}
	administrator, err := s.queries.IsAdministrator(ctx, job.PersonID)
	if err != nil {
		return TaskNotice{}, false, fmt.Errorf("read whether somebody is an administrator: %w", err)
	}
	tasks, err := s.Tasks(ctx, job.PersonID, administrator, today)
	if err != nil {
		return TaskNotice{}, false, err
	}
	tasks = slices.DeleteFunc(tasks, func(task Task) bool { return task.ApplicationID != job.ApplicationID })
	if len(tasks) == 0 || recipient.Email == nil || recipient.Status != StatusActive {
		return TaskNotice{}, false, nil
	}
	notice := TaskNotice{Email: *recipient.Email, Language: recipient.Locale, ApplicationName: tasks[0].ApplicationName}
	for _, task := range tasks {
		notice.Open = append(notice.Open, task.ID)
	}
	return notice, true, nil
}
