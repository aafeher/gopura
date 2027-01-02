package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aafeher/gopura/internal/store/generated"
)

var (
	// ErrNoApplication means that no application has this ID.
	ErrNoApplication = errors.New("no such application")
	// ErrNoRole means that the application has no role with this ID.
	ErrNoRole = errors.New("no such role")
	// ErrKeyTaken means that another application, or another role of the same one, has this key.
	ErrKeyTaken = errors.New("another one has this key")
	// ErrApplicationChanged means that somebody else changed the application in the meantime.
	ErrApplicationChanged = errors.New("the application has changed in the meantime")
	// ErrEntityIDTaken means that another application introduces itself with this name.
	ErrEntityIDTaken = errors.New("another one has this entity ID")
	// ErrEntityID means that an application with SAML has no entity ID, or that another one has one.
	ErrEntityID = errors.New("the entity ID does not fit the connection")
	// ErrRedirects means that a manual application has an address to return to, or that another one has none.
	ErrRedirects = errors.New("the addresses to return to do not fit the connection")
	// ErrLogoutURL means that an application without OIDC has an address for ended sessions.
	ErrLogoutURL = errors.New("the address for ended sessions does not fit the connection")
	// ErrNoOwner means that nobody has the ID of the owner, or that they have left.
	ErrNoOwner = errors.New("no such owner")
	// ErrNoApprover means that nobody has the ID of the approver, or that they have left.
	ErrNoApprover = errors.New("no such approver")
)

// What an application can be.
const (
	ApplicationActive  = "active"
	ApplicationRetired = "retired"
)

// Texts holds one text in several languages, by language tag.
type Texts = map[string]string

// ApplicationSettings are what an administrator says about an application, and can change.
type ApplicationSettings struct {
	Name, Description Texts
	URL               string
	// OwnerID is nil if the application has none.
	OwnerID *string
	// EntityID is the name with which the application introduces itself. It is there only for ConnectionSAML.
	EntityID string
	// RedirectURIs are where people come back to. With SAML the first one counts if the application does not say where.
	RedirectURIs []string
	// LogoutURL is where the application wants to hear that a session has ended, or empty. Only ConnectionOIDC can have it.
	LogoutURL string
	// PKCE and SignatureAlgorithm count only for ConnectionOIDC.
	PKCE               bool
	SignatureAlgorithm string
	// ReviewMonths is the time from one review of the access to the next. It is nil if there is none. A change counts from
	// Today.
	ReviewMonths *int32
	Today        time.Time
}

// NewApplication is an application that is added, with its roles.
type NewApplication struct {
	Key string
	// Connection says how the application learns who may use it: ConnectionOIDC, if it is empty. It never changes.
	Connection string
	ApplicationSettings
	Roles []NewRole
}

// Step says who decides about a request at its turn.
type Step struct {
	// Kind is one of those of the package access. PersonID is there only for ApproverPerson.
	Kind     string
	PersonID *string
}

// RoleSettings are what an administrator says about a role, and can change.
type RoleSettings struct {
	Name, Description Texts
	// Requestable says whether people can ask for the role themselves.
	Requestable bool
	// MaxDays is the longest time that somebody can ask for. It is nil if there is no limit.
	MaxDays *int32
	// Critical says that whoever approves a request has to have signed in a moment ago.
	Critical bool
	// Steps say who decides about a request, one after the other. There is at least one.
	Steps []Step
}

// NewRole is a role of an application that is added.
type NewRole struct {
	Key string
	RoleSettings
}

// ApplicationEntry is an application in the list.
type ApplicationEntry struct {
	ID, Key string
	Name    Texts
	URL     string
	Status  string
	// Connection is ConnectionOIDC, ConnectionSAML or ConnectionManual.
	Connection string
	// Ready says whether the sign-in engine has this version of the application. One that it never hears of is always ready.
	Ready bool
}

// ApplicationDetail is everything that the portal knows about an application.
type ApplicationDetail struct {
	ApplicationEntry
	Description Texts
	// Owner is nil if the application has none.
	Owner *PersonName
	// EntityID is empty except for ConnectionSAML.
	EntityID           string
	RedirectURIs       []string
	LogoutURL          string
	PKCE               bool
	SignatureAlgorithm string
	// Roles are in the order in which they were added.
	Roles []Role
	// ReviewMonths is the time from one review of the access to the next, and NextReview when that one begins. Both are nil if
	// there is no schedule.
	ReviewMonths *int32
	NextReview   *time.Time
	// OpenReview is the ID of the review that is under way, and ReviewUntil its last day. Otherwise both are nil.
	OpenReview  *string
	ReviewUntil *time.Time
	// Version changes with every change of the application or one of its roles. The reviews do not count.
	Version time.Time
}

// PersonName is somebody whom an application or a role names.
type PersonName struct {
	ID, DisplayName, Username string
}

// Role is a role of an application.
type Role struct {
	ID, Key string
	RoleSettings
	// Approvers has a place for each step. It is nil if the step does not name a person.
	Approvers []*PersonName
}

// Applications returns all applications, by key.
func (s *Store) Applications(ctx context.Context) ([]ApplicationEntry, error) {
	rows, err := s.queries.Applications(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the applications: %w", err)
	}
	applications := make([]ApplicationEntry, len(rows))
	for i, row := range rows {
		applications[i] = ApplicationEntry{ID: row.ID, Key: row.Key, Name: row.Name, URL: row.Url, Status: row.Status, Connection: row.Connection, Ready: row.Ready}
	}
	return applications, nil
}

// Application returns an application, or ErrNoApplication.
func (s *Store) Application(ctx context.Context, id string) (ApplicationDetail, error) {
	row, err := s.queries.ApplicationByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ApplicationDetail{}, ErrNoApplication
	}
	if err != nil {
		return ApplicationDetail{}, fmt.Errorf("read an application: %w", err)
	}
	roles, err := s.queries.RolesOfApplication(ctx, id)
	if err != nil {
		return ApplicationDetail{}, fmt.Errorf("read the roles of an application: %w", err)
	}
	steps, err := s.queries.ApprovalStepsOfApplication(ctx, id)
	if err != nil {
		return ApplicationDetail{}, fmt.Errorf("read the approval steps of an application: %w", err)
	}
	application := ApplicationDetail{
		ApplicationEntry: ApplicationEntry{
			ID: row.ID, Key: row.Key, Name: row.Name, URL: row.Url, Status: row.Status, Connection: row.Connection, Ready: row.Ready,
		},
		Description: row.Description, EntityID: text(row.EntityID), RedirectURIs: row.RedirectUris, LogoutURL: text(row.LogoutUrl), PKCE: row.Pkce, SignatureAlgorithm: row.SignatureAlgorithm,
		ReviewMonths: row.ReviewMonths, NextReview: row.NextReviewOn, OpenReview: row.ReviewID, ReviewUntil: row.ReviewDueOn,
		Roles: make([]Role, len(roles)), Version: row.UpdatedAt,
	}
	if row.OwnerID != nil {
		application.Owner = &PersonName{ID: *row.OwnerID, DisplayName: *row.OwnerName, Username: *row.OwnerUsername}
	}
	for i, role := range roles {
		application.Roles[i] = Role{ID: role.ID, Key: role.Key, RoleSettings: RoleSettings{
			Name: role.Name, Description: role.Description, Requestable: role.Requestable, MaxDays: role.MaxDays, Critical: role.Critical,
		}}
		for _, step := range steps {
			if step.RoleID != role.ID {
				continue
			}
			application.Roles[i].Steps = append(application.Roles[i].Steps, Step{Kind: step.ApproverKind, PersonID: step.ApproverID})
			application.Roles[i].Approvers = append(
				application.Roles[i].Approvers, personName(step.ApproverID, step.ApproverName, step.ApproverUsername))
		}
	}
	return application, nil
}

// AddApplication saves an application with its roles, and returns the ID. A job then sets it up in the sign-in engine. The
// errors are ErrKeyTaken, ErrEntityIDTaken, ErrNoOwner, ErrEntityID, ErrRedirects, ErrLogoutURL and NoApproverError.
func (s *Store) AddApplication(ctx context.Context, application NewApplication, actorID string, now time.Time) (string, error) {
	id := ""
	application.Connection = cmp.Or(application.Connection, ConnectionOIDC)
	if err := checkConnection(application.Connection, application.ApplicationSettings); err != nil {
		return "", err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		err := checkStays(ctx, queries, application.OwnerID, ErrNoOwner)
		if err != nil {
			return err
		}
		if id, err = queries.AddApplication(ctx, generated.AddApplicationParams{
			Key: application.Key, Name: application.Name, Description: orEmpty(application.Description), Url: application.URL,
			OwnerID: application.OwnerID, Connection: application.Connection, EntityID: orNil(application.EntityID), RedirectUris: append([]string{}, application.RedirectURIs...),
			LogoutUrl: orNil(application.LogoutURL), Pkce: application.PKCE,
			SignatureAlgorithm: application.SignatureAlgorithm, Now: now,
		}); err != nil {
			return err
		}
		entry := event{
			at: now, actorID: &actorID, action: "application.added", objectType: "application", objectID: id,
			after: map[string]any{
				"key": application.Key, "connection": application.Connection, "url": application.URL, "owner_id": application.OwnerID,
				"review_months": application.ReviewMonths,
			},
		}
		switch application.Connection {
		case ConnectionOIDC:
			maps.Copy(entry.after, map[string]any{
				"redirect_uris": application.RedirectURIs, "pkce": application.PKCE, "signature_algorithm": application.SignatureAlgorithm,
			})
			if application.LogoutURL != "" {
				entry.after["logout_url"] = application.LogoutURL
			}
		case ConnectionSAML:
			maps.Copy(entry.after, map[string]any{"entity_id": application.EntityID, "redirect_uris": application.RedirectURIs})
		}
		if err := addEvent(ctx, queries, entry); err != nil {
			return err
		}
		if err := queries.SetReviewMonths(ctx, generated.SetReviewMonthsParams{ID: id, Months: application.ReviewMonths, Today: application.Today}); err != nil {
			return err
		}
		for i, role := range application.Roles {
			err := addRole(ctx, queries, id, role, actorID, now)
			if wrong, ok := errors.AsType[NoApproverError](err); ok {
				return NoApproverError{Role: i, Step: wrong.Step}
			}
			if err != nil {
				return err
			}
		}
		return s.setUp(ctx, tx, id, application.Connection)
	})
	if nameTaken := violates(err, clientName); nameTaken && application.Connection == ConnectionSAML {
		return "", ErrEntityIDTaken
	} else if nameTaken || violates(err, "application_key_key") {
		return "", ErrKeyTaken
	}
	if err != nil {
		return "", fmt.Errorf("add an application: %w", err)
	}
	return id, nil
}

// clientName is the index that gives every application another name in the sign-in engine.
const clientName = "application_client_name"

func checkConnection(connection string, settings ApplicationSettings) error {
	if (connection == ConnectionSAML) != (settings.EntityID != "") {
		return ErrEntityID
	}
	if (connection == ConnectionManual) != (len(settings.RedirectURIs) == 0) {
		return ErrRedirects
	}
	if connection != ConnectionOIDC && settings.LogoutURL != "" {
		return ErrLogoutURL
	}
	return nil
}

// orNil returns nil for an empty text, and text an empty one for nil.
func orNil(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// NoApproverError is ErrNoApprover, and says which step of which role it is, as places in the lists.
type NoApproverError struct{ Role, Step int }

func (NoApproverError) Error() string { return ErrNoApprover.Error() }

// Is makes it an ErrNoApprover.
func (NoApproverError) Is(target error) bool { return target == ErrNoApprover }

// checkStays returns the error otherwise if somebody is named who has left, or who does not exist.
func checkStays(ctx context.Context, queries *generated.Queries, id *string, otherwise error) error {
	if id == nil {
		return nil
	}
	stays, err := staysHere(ctx, queries, *id)
	if err == nil && !stays {
		return otherwise
	}
	return err
}

func addRole(ctx context.Context, queries *generated.Queries, applicationID string, role NewRole, actorID string, now time.Time) error {
	if err := checkApprovers(ctx, queries, role.Steps, nil); err != nil {
		return err
	}
	id, err := queries.AddRole(ctx, generated.AddRoleParams{
		ApplicationID: applicationID, Key: role.Key, Name: role.Name, Description: orEmpty(role.Description),
		Requestable: role.Requestable, MaxDays: role.MaxDays, Critical: role.Critical, Now: now,
	})
	if err != nil {
		return err
	}
	if err := addSteps(ctx, queries, id, role.Steps, now); err != nil {
		return err
	}
	kinds, people := noteSteps(role.Steps)
	return addEvent(ctx, queries, event{
		at: now, actorID: &actorID, action: "role.added", objectType: "role", objectID: id,
		after: map[string]any{
			"application_id": applicationID, "key": role.Key, "requestable": role.Requestable, "max_days": role.MaxDays, "critical": role.Critical,
			"approver_kind": kinds, "approver_id": people,
		},
	})
}

// checkApprovers refuses whoever has left, except for those who were there before.
func checkApprovers(ctx context.Context, queries *generated.Queries, steps, before []Step) error {
	for i, step := range steps {
		if step.PersonID == nil || slices.ContainsFunc(before, func(one Step) bool { return equal(one.PersonID, step.PersonID) }) {
			continue
		}
		if err := checkStays(ctx, queries, step.PersonID, NoApproverError{Step: i}); err != nil {
			return err
		}
	}
	return nil
}

func addSteps(ctx context.Context, queries *generated.Queries, roleID string, steps []Step, now time.Time) error {
	if len(steps) == 0 {
		return errors.New("a role without a step") // Nobody would have to agree.
	}
	for i, step := range steps {
		if err := queries.AddApprovalStep(ctx, generated.AddApprovalStepParams{
			RoleID: roleID, Position: int32(i) + 1, ApproverKind: step.Kind, ApproverID: step.PersonID, Now: now,
		}); err != nil {
			return err
		}
	}
	return nil
}

// noteSteps returns what the log says about steps: the kinds, and the people among them, in their order.
func noteSteps(steps []Step) (kinds, people []string) {
	kinds, people = []string{}, []string{}
	for _, step := range steps {
		kinds = append(kinds, step.Kind)
		if step.PersonID != nil {
			people = append(people, *step.PersonID)
		}
	}
	return kinds, people
}

func violates(err error, constraint string) bool {
	broken, ok := errors.AsType[*pgconn.PgError](err)
	return ok && broken.ConstraintName == constraint
}

// changeApplication locks an application, lets change do its part, and adds the job that passes the result on. Change says
// whether there is anything new. If the application does not exist, the error is ErrNoApplication.
func (s *Store) changeApplication(
	ctx context.Context, id string, change func(pgx.Tx, *generated.Queries, generated.LockApplicationRow) (changed bool, err error),
) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		before, err := queries.LockApplication(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoApplication
		}
		if err != nil {
			return err
		}
		if changed, err := change(tx, queries, before); err != nil || !changed {
			return err
		}
		return s.setUp(ctx, tx, id, before.Connection)
	})
	if err != nil {
		return fmt.Errorf("change an application: %w", err)
	}
	return nil
}

// setUp lets the sign-in engine know about an application, or about a change of it.
func (s *Store) setUp(ctx context.Context, tx pgx.Tx, id, connection string) error {
	if connection == ConnectionManual {
		return nil
	}
	return s.addJob(ctx, tx, ApplicationJob{ApplicationID: id})
}

// EditApplication changes the settings of an application. Version is the one that whoever makes the change has seen. An
// owner who has left may stay, but cannot be chosen. The errors are ErrNoApplication, ErrApplicationChanged,
// ErrEntityID, ErrEntityIDTaken, ErrRedirects, ErrLogoutURL and ErrNoOwner.
func (s *Store) EditApplication(
	ctx context.Context, id string, version time.Time, wanted ApplicationSettings, actorID string, now time.Time,
) error {
	wanted.Description = orEmpty(wanted.Description)
	return s.changeApplication(ctx, id, func(tx pgx.Tx, queries *generated.Queries, seen generated.LockApplicationRow) (bool, error) {
		if !seen.UpdatedAt.Equal(version) {
			return false, ErrApplicationChanged
		}
		if err := checkConnection(seen.Connection, wanted); err != nil {
			return false, err
		}
		// The log holds no texts that people write, only that they are new.
		texts := changedTexts(seen.Name, wanted.Name, seen.Description, wanted.Description)
		before, after, note := differences()
		newOwner := !equal(seen.OwnerID, wanted.OwnerID)
		note(seen.Url != wanted.URL, "url", seen.Url, wanted.URL)
		note(newOwner, "owner_id", seen.OwnerID, wanted.OwnerID)
		note(text(seen.EntityID) != wanted.EntityID, "entity_id", seen.EntityID, wanted.EntityID)
		note(!slices.Equal(seen.RedirectUris, wanted.RedirectURIs), "redirect_uris", seen.RedirectUris, wanted.RedirectURIs)
		note(text(seen.LogoutUrl) != wanted.LogoutURL, "logout_url", seen.LogoutUrl, orNil(wanted.LogoutURL))
		note(seen.Pkce != wanted.PKCE, "pkce", seen.Pkce, wanted.PKCE)
		note(seen.SignatureAlgorithm != wanted.SignatureAlgorithm, "signature_algorithm", seen.SignatureAlgorithm, wanted.SignatureAlgorithm)
		newReviews := !equal(seen.ReviewMonths, wanted.ReviewMonths)
		note(newReviews, "review_months", seen.ReviewMonths, wanted.ReviewMonths)
		if len(texts) > 0 {
			after["fields"] = texts
		}
		if len(after) == 0 {
			return false, nil
		}
		if newReviews {
			if err := queries.SetReviewMonths(ctx, generated.SetReviewMonthsParams{ID: id, Months: wanted.ReviewMonths, Today: wanted.Today}); err != nil {
				return false, err
			}
		}
		if newOwner {
			if err := checkStays(ctx, queries, wanted.OwnerID, ErrNoOwner); err != nil {
				return false, err
			}
			if seen.Connection == ConnectionManual {
				// What waits there is theirs from now on.
				if err := s.addJob(ctx, tx, TaskNoticeJob{Notice: NoticeTasks, ApplicationID: id}); err != nil {
					return false, err
				}
			}
		}
		err := queries.EditApplication(ctx, generated.EditApplicationParams{
			ID: id, Name: wanted.Name, Description: wanted.Description, Url: wanted.URL, OwnerID: wanted.OwnerID, EntityID: orNil(wanted.EntityID),
			RedirectUris: append([]string{}, wanted.RedirectURIs...), LogoutUrl: orNil(wanted.LogoutURL), Pkce: wanted.PKCE,
			SignatureAlgorithm: wanted.SignatureAlgorithm, Now: now,
		})
		if violates(err, clientName) {
			return false, ErrEntityIDTaken
		}
		if err != nil {
			return false, err
		}
		return true, addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "application.changed", objectType: "application", objectID: id, before: before, after: after,
		})
	})
}

// differences returns two entries for the log, and a function that puts into both of them what has changed.
func differences() (before, after map[string]any, note func(changed bool, name string, old, value any)) {
	before, after = map[string]any{}, map[string]any{}
	return before, after, func(changed bool, name string, old, value any) {
		if changed {
			before[name], after[name] = old, value
		}
	}
}

func changedTexts(name, newName, description, newDescription Texts) []string {
	var changed []string
	if !maps.Equal(name, newName) {
		changed = append(changed, "name")
	}
	if !maps.Equal(description, newDescription) {
		changed = append(changed, "description")
	}
	return changed
}

// SetApplicationActive retires an application, so that nobody can sign in there any more, or takes that back. Nothing is
// deleted. The error is ErrNoApplication.
func (s *Store) SetApplicationActive(ctx context.Context, id string, wanted bool, actorID string, now time.Time) error {
	return s.changeApplication(ctx, id, func(_ pgx.Tx, queries *generated.Queries, before generated.LockApplicationRow) (bool, error) {
		action, status := "application.retired", ApplicationRetired
		if wanted {
			action, status = "application.reinstated", ApplicationActive
		}
		if before.Status == status {
			return false, nil
		}
		if err := queries.SetApplicationStatus(ctx, generated.SetApplicationStatusParams{ID: id, Status: status, Now: now}); err != nil {
			return false, err
		}
		return true, addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: action, objectType: "application", objectID: id,
			before: map[string]any{"status": before.Status}, after: map[string]any{"status": status},
		})
	})
}

// AddRole adds a role to an application. The errors are ErrNoApplication, ErrKeyTaken and
// ErrNoApprover.
func (s *Store) AddRole(ctx context.Context, applicationID string, role NewRole, actorID string, now time.Time) error {
	err := s.changeApplication(ctx, applicationID, func(_ pgx.Tx, queries *generated.Queries, _ generated.LockApplicationRow) (bool, error) {
		if err := addRole(ctx, queries, applicationID, role, actorID, now); err != nil {
			return false, err
		}
		return true, queries.TouchApplication(ctx, generated.TouchApplicationParams{ID: applicationID, Now: now})
	})
	if violates(err, "role_key") {
		return ErrKeyTaken
	}
	return err
}

// EditRole changes everything about a role but its key. Version is the one of the application that whoever makes the change
// has seen. An approver who has left may stay, but cannot be chosen. The errors are ErrNoApplication, ErrApplicationChanged,
// ErrNoRole and ErrNoApprover.
func (s *Store) EditRole(
	ctx context.Context, applicationID, id string, version time.Time, wanted RoleSettings, actorID string, now time.Time,
) error {
	wanted.Description = orEmpty(wanted.Description)
	return s.changeApplication(ctx, applicationID, func(_ pgx.Tx, queries *generated.Queries, application generated.LockApplicationRow) (bool, error) {
		seen, err := queries.RoleOfApplication(ctx, generated.RoleOfApplicationParams{ID: id, ApplicationID: applicationID})
		if errors.Is(err, pgx.ErrNoRows) {
			return false, ErrNoRole
		}
		if err != nil {
			return false, err
		}
		if !application.UpdatedAt.Equal(version) {
			return false, ErrApplicationChanged
		}
		rows, err := queries.ApprovalSteps(ctx, id)
		if err != nil {
			return false, err
		}
		steps := make([]Step, len(rows))
		for i, row := range rows {
			steps[i] = Step{Kind: row.ApproverKind, PersonID: row.ApproverID}
		}
		before, after, note := differences()
		kinds, people := noteSteps(steps)
		newKinds, newPeople := noteSteps(wanted.Steps)
		newSteps := !slices.Equal(kinds, newKinds) || !slices.Equal(people, newPeople)
		note(seen.Requestable != wanted.Requestable, "requestable", seen.Requestable, wanted.Requestable)
		note(!equal(seen.MaxDays, wanted.MaxDays), "max_days", seen.MaxDays, wanted.MaxDays)
		note(seen.Critical != wanted.Critical, "critical", seen.Critical, wanted.Critical)
		// Both, because neither of them says alone who decides when.
		note(newSteps, "approver_kind", kinds, newKinds)
		note(newSteps, "approver_id", people, newPeople)
		if texts := changedTexts(seen.Name, wanted.Name, seen.Description, wanted.Description); len(texts) > 0 {
			after["fields"] = texts
		}
		if len(after) == 0 {
			return false, nil
		}
		after["application_id"] = applicationID
		if err := checkApprovers(ctx, queries, wanted.Steps, steps); err != nil {
			return false, err
		}
		if err := queries.EditRole(ctx, generated.EditRoleParams{
			ID: id, Name: wanted.Name, Description: wanted.Description, Requestable: wanted.Requestable, MaxDays: wanted.MaxDays, Critical: wanted.Critical, Now: now,
		}); err != nil {
			return false, err
		}
		if newSteps {
			if err := queries.ForgetApprovalSteps(ctx, id); err != nil {
				return false, err
			}
			if err := addSteps(ctx, queries, id, wanted.Steps, now); err != nil {
				return false, err
			}
		}
		if err := queries.TouchApplication(ctx, generated.TouchApplicationParams{ID: applicationID, Now: now}); err != nil {
			return false, err
		}
		return true, addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "role.changed", objectType: "role", objectID: id, before: before, after: after,
		})
	})
}

// NoteClientSecret notes that somebody asks for the client secret of an application, or for a new one. It comes before the
// question to the engine: if the answer gets lost, the log still says why the earlier secret does not work any more. The
// error is ErrNoApplication.
func (s *Store) NoteClientSecret(ctx context.Context, id string, renew bool, actorID string, now time.Time) error {
	return s.changeApplication(ctx, id, func(_ pgx.Tx, queries *generated.Queries, seen generated.LockApplicationRow) (bool, error) {
		if seen.Connection != ConnectionOIDC {
			return false, ErrNoApplication // It has none.
		}
		action := "application.secret_shown"
		if renew {
			action = "application.secret_renewed"
		}
		return false, addEvent(ctx, queries, event{at: now, actorID: &actorID, action: action, objectType: "application", objectID: id})
	})
}

// CheckApplications adds a job for every application, which corrects it in the sign-in engine. One that already waits is
// enough.
func (s *Store) CheckApplications(ctx context.Context) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ids, err := s.queries.WithTx(tx).ApplicationIDs(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := s.jobs.InsertTx(ctx, tx, ApplicationJob{ApplicationID: id}, &onlyOne); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("check the applications: %w", err)
	}
	return nil
}

// ApplicationIsSetUp notes that the sign-in engine has this version of an application. The groups are by the ID of their role.
func (s *Store) ApplicationIsSetUp(ctx context.Context, id string, version time.Time, client string, groups map[string]string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := queries.NoteClient(ctx, generated.NoteClientParams{ID: id, KeycloakClientID: client, Version: version}); err != nil {
			return err
		}
		for role, group := range groups {
			if err := queries.NoteGroup(ctx, generated.NoteGroupParams{ID: role, KeycloakGroupID: group}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("note that an application is set up: %w", err)
	}
	return nil
}

// ApplicationIsUncertain notes that nobody knows which version of an application the sign-in engine has.
func (s *Store) ApplicationIsUncertain(ctx context.Context, id string) error {
	if err := s.queries.ForgetVersion(ctx, id); err != nil {
		return fmt.Errorf("note that an application is not set up: %w", err)
	}
	return nil
}

func orEmpty(texts Texts) Texts {
	if texts == nil {
		return Texts{}
	}
	return texts
}

// staysHere says whether somebody has this ID, and has not left and is not about to.
func staysHere(ctx context.Context, queries *generated.Queries, id string) (bool, error) {
	person, err := queries.PersonByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return person.EndsOn == nil && person.Status != StatusLeft, err
}
