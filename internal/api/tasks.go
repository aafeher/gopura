package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store"
)

// Task is exported because its name becomes the name of the type in the client.
type Task struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind" enum:"give,take" doc:"Whether the person gets the role in the application, or does not have it any more"`
	Since       time.Time  `json:"since"`
	Person      PersonName `json:"person"`
	Application Named      `json:"application"`
	Role        Named      `json:"role"`
	URL         string     `json:"url" doc:"Where people open the application"`
}

// TaskList is exported for the same reason.
type TaskList struct {
	Tasks []Task `json:"tasks" nullable:"false" doc:"What waits longest is the first"`
}

type (
	tasksOutput struct{ Body TaskList }
	taskInput   struct {
		ID string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	}
)

func (s *server) registerTasks() {
	register(s, operation{
		id: "list-tasks", method: http.MethodGet, path: "/tasks",
		summary:    "What the person who is signed in can do by hand in applications that the portal cannot reach",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*tasksOutput, error) {
		current := currentSession(ctx)
		return s.access.tasks(ctx, current.personID, current.administrator)
	})
	register(s, operation{
		id: "finish-task", method: http.MethodPost, path: "/tasks/{id}/completion", summary: "Say that a task is done in the application",
		permission: permissionSignedIn, status: http.StatusNoContent, errors: []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *taskInput) (*struct{}, error) {
		now := s.access.now()
		err := s.access.store.FinishTask(ctx, input.ID, currentSession(ctx).personID, access.Today(now, s.access.zone), now)
		switch {
		case errors.Is(err, store.ErrNoTask):
			return nil, fail(codeNotFound)
		case errors.Is(err, store.ErrTaskClosed):
			return nil, fail(codeTaskClosed)
		case errors.Is(err, access.ErrSelfApproval):
			return nil, fail(codeSelfApproval)
		}
		return nil, err
	})
}

func (a *Access) tasks(ctx context.Context, personID string, administrator bool) (*tasksOutput, error) {
	found, err := a.store.Tasks(ctx, personID, administrator, access.Today(a.now(), a.zone))
	if err != nil {
		return nil, err
	}
	list := TaskList{Tasks: make([]Task, len(found))}
	for i, task := range found {
		kind := "take"
		if task.Gives {
			kind = "give"
		}
		list.Tasks[i] = Task{
			ID: task.ID, Kind: kind, Since: task.Since, Person: PersonName(task.Person), URL: task.URL,
			Application: Named{ID: task.ApplicationID, Name: task.ApplicationName}, Role: Named{ID: task.RoleID, Name: task.RoleName},
		}
	}
	return &tasksOutput{Body: list}, nil
}
