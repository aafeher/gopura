package api

import (
	"context"
	"net/http"
)

type sessionOutput struct {
	Body struct {
		DisplayName string `json:"displayName" doc:"Name of the person who is signed in"`
	}
}

func (s *server) registerSession() {
	register(s, operation{
		id:         "get-session",
		method:     http.MethodGet,
		path:       "/session",
		summary:    "Who is signed in",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*sessionOutput, error) {
		output := &sessionOutput{}
		output.Body.DisplayName = currentSession(ctx).displayName
		return output, nil
	})
}

// currentSession returns the session that authorize found. Only operations for signed-in people may call it:
// without a session it panics.
func currentSession(ctx context.Context) *session {
	return ctx.Value(sessionKey{}).(*session)
}
