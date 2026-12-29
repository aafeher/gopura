package api

import (
	"context"
	"net/http"
)

// CurrentSession is exported because its name becomes the name of the type in the client.
type CurrentSession struct {
	PersonID      string `json:"personId" doc:"Stays the same at every sign-in of this person"`
	DisplayName   string `json:"displayName" doc:"Name of the person who is signed in"`
	Administrator bool   `json:"administrator" doc:"Whether the person may manage the portal"`
}

type sessionOutput struct {
	Body CurrentSession
}

// SignedOut is exported for the same reason.
type SignedOut struct {
	Everywhere bool `json:"everywhere" doc:"False if the sign-in engine did not answer. Then closing the browser ends its session."`
}

type signedOutOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      SignedOut
}

func (s *server) registerSession() {
	register(s, operation{
		id:         "get-session",
		method:     http.MethodGet,
		path:       "/session",
		summary:    "Who is signed in",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*sessionOutput, error) {
		current := currentSession(ctx)
		return &sessionOutput{Body: CurrentSession{PersonID: current.personID, DisplayName: current.displayName, Administrator: current.administrator}}, nil
	})
	register(s, operation{
		id:         "end-session",
		method:     http.MethodDelete,
		path:       "/session",
		summary:    "Sign out",
		permission: permissionSignedIn,
	}, func(ctx context.Context, _ *struct{}) (*signedOutOutput, error) {
		everywhere, err := s.sessions.end(ctx, currentSession(ctx))
		if err != nil {
			return nil, err
		}
		return &signedOutOutput{SetCookie: without(sessionCookie), Body: SignedOut{Everywhere: everywhere}}, nil
	})
}

// currentSession returns the session that authorize found. Only operations for signed-in people may call it:
// without a session it panics.
func currentSession(ctx context.Context) *session {
	return ctx.Value(sessionKey{}).(*session)
}
