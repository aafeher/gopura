package api

import (
	"context"
	"net/http"
)

// CurrentSession is exported because its name becomes the name of the type in the client.
type CurrentSession struct {
	DisplayName string `json:"displayName" doc:"Name of the person who is signed in"`
}

type sessionOutput struct {
	Body CurrentSession
}

func (s *server) registerSession() {
	register(s, operation{
		id:         "get-session",
		method:     http.MethodGet,
		path:       "/session",
		summary:    "Who is signed in",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*sessionOutput, error) {
		return &sessionOutput{Body: CurrentSession{DisplayName: currentSession(ctx).displayName}}, nil
	})
}

// currentSession returns the session that authorize found. Only operations for signed-in people may call it:
// without a session it panics.
func currentSession(ctx context.Context) *session {
	return ctx.Value(sessionKey{}).(*session)
}
