package api

import (
	"context"
	"net/http"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store"
)

// ReportApplication is exported because its name becomes the name of the type in the client.
type ReportApplication struct {
	Named
	Connection string `json:"connection" enum:"oidc,manual"`
	Retired    bool   `json:"retired" doc:"It was not in use. Nobody could sign in there through the portal, or request it."`
}

// ReportDecision is exported for the same reason.
type ReportDecision struct {
	By PersonName `json:"by"`
	On string     `json:"on" format:"date"`
}

// ReportAccess is exported for the same reason.
type ReportAccess struct {
	ID            string           `json:"id"`
	ApplicationID string           `json:"applicationId"`
	State         string           `json:"state" enum:"active,waits,left" doc:"Waits: approved, but nobody had given it yet. Left: it had ended, but nobody had taken it away yet."`
	Person        PersonName       `json:"person"`
	Role          Named            `json:"role"`
	Since         string           `json:"since" format:"date"`
	LastDay       string           `json:"lastDay" format:"date"`
	EndedOn       string           `json:"endedOn,omitempty" format:"date" doc:"Missing if it had not ended by the end of the day"`
	EndReason     string           `json:"endReason,omitempty" enum:"expired,revoked,review,left"`
	Approvals     []ReportDecision `json:"approvals" nullable:"false" doc:"Who approved it, in the order of the steps"`
	Confirmed     *ReportDecision  `json:"confirmed,omitempty" doc:"The last review that kept it. Missing if there was none since the approval."`
}

// ReportPortalRole is exported for the same reason.
type ReportPortalRole struct {
	Role    string     `json:"role" enum:"administrator,auditor"`
	Person  PersonName `json:"person"`
	Since   string     `json:"since" format:"date"`
	EndedOn string     `json:"endedOn,omitempty" format:"date" doc:"Missing if it had not ended by the end of the day"`
}

// Report is exported for the same reason.
type Report struct {
	Day          string              `json:"day" format:"date"`
	Today        string              `json:"today" format:"date"`
	Applications []ReportApplication `json:"applications" nullable:"false" doc:"All that were there on that day, also those that nobody had access to"`
	Access       []ReportAccess      `json:"access" nullable:"false" doc:"Everything that somebody had at some time of the day, in the order of the applications"`
	PortalRoles  []ReportPortalRole  `json:"portalRoles" nullable:"false"`
	Differences  int                 `json:"differences" doc:"How many differences between the approved access and the real one were known on that day"`
	CheckedOn    string              `json:"checkedOn,omitempty" format:"date" doc:"The day on which that was looked at last. Missing if it never was."`
}

type (
	reportInput struct {
		Day string `query:"day" format:"date" doc:"As the organization counts it. Today without it."`
	}
	reportOutput struct{ Body Report }
)

func (s *server) registerReport() {
	register(s, operation{
		id: "get-report", method: http.MethodGet, path: "/report",
		summary:    "Who had access on a day, who approved it, and when it was last confirmed. Names are the ones of today.",
		permission: permissionAdministrator,
	}, func(ctx context.Context, input *reportInput) (*reportOutput, error) {
		return s.access.report(ctx, input.Day)
	})
}

func (a *Access) report(ctx context.Context, wanted string) (*reportOutput, error) {
	today := access.Today(a.now(), a.zone)
	day := today
	if wanted != "" {
		var err error
		if day, err = time.Parse(time.DateOnly, wanted); err != nil || day.After(today) {
			return nil, invalid("query.day")
		}
	}
	// Today is not over yet, but nothing has happened after this moment.
	found, err := a.store.Report(ctx, access.DayStart(day, a.zone), access.DayStart(day.AddDate(0, 0, 1), a.zone))
	if err != nil {
		return nil, err
	}
	on := func(moment time.Time) string { return access.Today(moment, a.zone).Format(time.DateOnly) }
	decision := func(one store.ReportDecision) ReportDecision {
		return ReportDecision{By: PersonName(one.By), On: on(one.At)}
	}
	report := Report{
		Day: day.Format(time.DateOnly), Today: today.Format(time.DateOnly), Differences: found.Differences,
		Applications: make([]ReportApplication, len(found.Applications)), Access: make([]ReportAccess, len(found.Access)),
		PortalRoles: make([]ReportPortalRole, len(found.PortalRoles)),
	}
	if found.DriftCheck != nil {
		report.CheckedOn = on(*found.DriftCheck)
	}
	for i, one := range found.Applications {
		report.Applications[i] = ReportApplication{Named: Named{ID: one.ID, Name: one.Name}, Connection: one.Connection, Retired: one.Retired}
	}
	for i, one := range found.Access {
		held := ReportAccess{
			ID: one.ID, ApplicationID: one.ApplicationID, State: one.State, Person: PersonName(one.Person), Role: Named{ID: one.RoleID, Name: one.RoleName},
			Since: on(one.Since), LastDay: one.LastDay.Format(time.DateOnly), EndReason: one.EndReason, Approvals: make([]ReportDecision, len(one.Approvals)),
		}
		if one.EndedAt != nil {
			held.EndedOn = on(*one.EndedAt)
		}
		for at, approval := range one.Approvals {
			held.Approvals[at] = decision(approval)
		}
		if one.Confirmed != nil {
			confirmed := decision(*one.Confirmed)
			held.Confirmed = &confirmed
		}
		report.Access[i] = held
	}
	for i, one := range found.PortalRoles {
		report.PortalRoles[i] = ReportPortalRole{Role: one.Role, Person: PersonName(one.Person), Since: on(one.Since)}
		if one.EndedAt != nil {
			report.PortalRoles[i].EndedOn = on(*one.EndedAt)
		}
	}
	return &reportOutput{Body: report}, nil
}
