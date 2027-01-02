package api

import (
	"context"
	"net/http"

	"github.com/aafeher/gopura/internal/store"
)

// CurrentSession is exported because its name becomes the name of the type in the client.
type CurrentSession struct {
	PersonID      string `json:"personId" doc:"Stays the same at every sign-in of this person"`
	DisplayName   string `json:"displayName" doc:"Name of the person who is signed in"`
	Administrator bool   `json:"administrator" doc:"Whether the person may manage the portal"`
	Auditor       bool   `json:"auditor" doc:"Whether the person may read the log and the reports. An administrator may without this."`
	Settings
}

// Settings is exported for the same reason.
type Settings struct {
	Language *string `json:"language,omitempty" pattern:"^([a-z]{2,3}(-[A-Za-z0-9]{2,8})*|browser)$" maxLength:"35" doc:"Language tag, or 'browser' for the one of the browser. Missing if nothing was chosen."`
	Theme    *string `json:"theme,omitempty" enum:"system,dark,light" doc:"Missing if nothing was chosen"`
}

// SettingsChange is exported for the same reason.
type SettingsChange struct {
	PersonID string `json:"personId" maxLength:"36" doc:"Whom the page shows. If somebody else is signed in by now, nothing is stored."`
	Settings
}

type settingsInput struct {
	Body SettingsChange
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
		return &sessionOutput{Body: CurrentSession{
			PersonID: current.personID, DisplayName: current.displayName, Administrator: current.administrator, Auditor: current.auditor,
			Settings: Settings{Language: current.settings.Locale, Theme: current.settings.Theme},
		}}, nil
	})
	register(s, operation{
		id:         "change-settings",
		method:     http.MethodPatch,
		path:       "/session/settings",
		summary:    "Change the own language and theme, on every device. What is missing stays as it is.",
		permission: permissionSignedIn,
		status:     http.StatusNoContent,
		errors:     []int{http.StatusConflict},
	}, func(ctx context.Context, input *settingsInput) (*struct{}, error) {
		// Another tab of the same browser can have changed the person.
		if input.Body.PersonID != currentSession(ctx).personID {
			return nil, newProblem(http.StatusConflict, codeOtherPerson)
		}
		return nil, s.sessions.store.SaveSettings(ctx, currentSession(ctx).personID, store.Settings{Locale: input.Body.Language, Theme: input.Body.Theme})
	})
	register(s, operation{
		id:         "end-session",
		method:     http.MethodDelete,
		path:       "/session",
		summary:    "Sign out",
		permission: permissionSignedIn,
		unlimited:  true,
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
