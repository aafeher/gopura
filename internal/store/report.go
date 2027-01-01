package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/generated"
)

// What an access in the report was like.
const (
	HeldActive = "active"
	// HeldWaits means that it was approved, but neither the sign-in engine nor a person had given it yet.
	HeldWaits = "waits"
	// HeldLeft means that it had ended, but nobody had taken it away yet.
	HeldLeft = "left"
)

// Report says who had access during a day. Names are the ones of today.
type Report struct {
	// Applications are all that were there, also those that nobody had access to.
	Applications []ReportApplication
	// Access is in the order of the applications.
	Access      []ReportAccess
	PortalRoles []ReportPortalRole
	// Differences is how many differences between the approved access and the real one were known. DriftCheck is when that was
	// looked at last, or nil.
	Differences int
	DriftCheck  *time.Time
}

// ReportApplication is an application in the report. Retired says that it was not in use.
type ReportApplication struct {
	ID         string
	Name       Texts
	Connection string
	Retired    bool
}

// ReportAccess is a role that somebody had.
type ReportAccess struct {
	ID, ApplicationID string
	State             string
	Person            PersonName
	RoleID            string
	RoleName          Texts
	Since, LastDay    time.Time
	// EndedAt is nil if it had not ended by the end of the day. Otherwise EndReason says why.
	EndedAt   *time.Time
	EndReason string
	// Approvals are in the order of the steps.
	Approvals []ReportDecision
	// Confirmed is the last review in which somebody kept it, or nil.
	Confirmed *ReportDecision
}

// ReportDecision is who decided, and when.
type ReportDecision struct {
	By PersonName
	At time.Time
}

// ReportPortalRole is a role in the portal itself. EndedAt is nil if it had not ended by the end of the day.
type ReportPortalRole struct {
	Role    string
	Person  PersonName
	Since   time.Time
	EndedAt *time.Time
}

// Report returns how the access was between two moments, the beginning and the end of a day. Everything is read at one moment.
func (s *Store) Report(ctx context.Context, since, until time.Time) (Report, error) {
	var report Report
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		applications, err := queries.ReportApplications(ctx, until)
		if err != nil {
			return err
		}
		for _, row := range applications {
			report.Applications = append(report.Applications, ReportApplication(row))
		}
		if report.Access, err = reportAccess(ctx, queries, since, until); err != nil {
			return err
		}
		roles, err := queries.ReportPortalRoles(ctx, generated.ReportPortalRolesParams{Since: since, Until: until})
		if err != nil {
			return err
		}
		for _, row := range roles {
			ended := row.EndedAt
			if ended != nil && !ended.Before(until) {
				ended = nil // Nobody knew that yet.
			}
			report.PortalRoles = append(report.PortalRoles, ReportPortalRole{
				Role: row.Role, Person: PersonName{ID: row.PersonID, DisplayName: row.PersonName, Username: row.PersonUsername}, Since: row.CreatedAt, EndedAt: ended,
			})
		}
		differences, err := queries.ReportDifferences(ctx, generated.ReportDifferencesParams{Since: since, Until: until})
		if err != nil {
			return err
		}
		report.Differences = int(differences)
		checked, err := queries.ReportDriftCheck(ctx, until)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		report.DriftCheck = &checked
		return err
	})
	if err != nil {
		return Report{}, fmt.Errorf("report the access: %w", err)
	}
	return report, nil
}

func reportAccess(ctx context.Context, queries *generated.Queries, since, until time.Time) ([]ReportAccess, error) {
	rows, err := queries.ReportAccess(ctx, generated.ReportAccessParams{Since: since, Until: until})
	if err != nil {
		return nil, err
	}
	held, ids, at := make([]ReportAccess, len(rows)), make([]string, len(rows)), make(map[string]int, len(rows))
	for i, row := range rows {
		ids[i], at[row.ID] = row.ID, i
		held[i] = ReportAccess{
			ID: row.ID, ApplicationID: row.ApplicationID, State: HeldActive,
			Person: PersonName{ID: row.PersonID, DisplayName: row.PersonName, Username: row.PersonUsername},
			RoleID: row.RoleID, RoleName: row.RoleName, Since: row.BeganAt, LastDay: row.ValidUntil,
		}
		// Nobody knew at that time that it would end later.
		if row.EndedAt != nil && row.EndedAt.Before(until) {
			held[i].EndedAt, held[i].EndReason = row.EndedAt, *row.EndReason
		}
		switch {
		case row.EndedAt != nil && row.EndedAt.Before(since):
			held[i].State = HeldLeft
		case row.Waits:
			held[i].State = HeldWaits
		}
		if by := personName(row.ConfirmedByID, row.ConfirmedByName, row.ConfirmedByUsername); by != nil {
			held[i].Confirmed = &ReportDecision{By: *by, At: *row.ConfirmedAt}
		}
	}
	approvals, err := queries.ReportApprovals(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range approvals {
		one := &held[at[row.AssignmentID]]
		one.Approvals = append(one.Approvals, ReportDecision{By: PersonName{ID: row.PersonID, DisplayName: row.PersonName, Username: row.PersonUsername}, At: row.DecidedAt})
	}
	return held, nil
}
