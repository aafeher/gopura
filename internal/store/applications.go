package store

import (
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
	// ErrNoOwner means that nobody has the ID of the owner, or that they have left.
	ErrNoOwner = errors.New("no such owner")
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
	OwnerID            *string
	RedirectURIs       []string
	PKCE               bool
	SignatureAlgorithm string
}

// NewApplication is an application that is added, with its roles.
type NewApplication struct {
	Key string
	ApplicationSettings
	Roles []NewRole
}

// NewRole is a role of an application that is added.
type NewRole struct {
	Key               string
	Name, Description Texts
}

// ApplicationEntry is an application in the list.
type ApplicationEntry struct {
	ID, Key string
	Name    Texts
	URL     string
	Status  string
	// Ready says whether the sign-in engine has this version of the application.
	Ready bool
}

// ApplicationDetail is everything that the portal knows about an application.
type ApplicationDetail struct {
	ApplicationEntry
	Description Texts
	// Owner is nil if the application has none.
	Owner              *Owner
	RedirectURIs       []string
	PKCE               bool
	SignatureAlgorithm string
	// Roles are in the order in which they were added.
	Roles []Role
	// Version changes with every change of the application or one of its roles.
	Version time.Time
}

// Owner is the owner of an application.
type Owner struct {
	ID, DisplayName, Username string
}

// Role is a role of an application.
type Role struct {
	ID, Key           string
	Name, Description Texts
}

// Applications returns all applications, by key.
func (s *Store) Applications(ctx context.Context) ([]ApplicationEntry, error) {
	rows, err := s.queries.Applications(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the applications: %w", err)
	}
	applications := make([]ApplicationEntry, len(rows))
	for i, row := range rows {
		applications[i] = ApplicationEntry{ID: row.ID, Key: row.Key, Name: row.Name, URL: row.Url, Status: row.Status, Ready: row.Ready}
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
	application := ApplicationDetail{
		ApplicationEntry: ApplicationEntry{
			ID: row.ID, Key: row.Key, Name: row.Name, URL: row.Url, Status: row.Status, Ready: row.Ready,
		},
		Description: row.Description, RedirectURIs: row.RedirectUris, PKCE: row.Pkce, SignatureAlgorithm: row.SignatureAlgorithm,
		Roles: make([]Role, len(roles)), Version: row.UpdatedAt,
	}
	if row.OwnerID != nil {
		application.Owner = &Owner{ID: *row.OwnerID, DisplayName: *row.OwnerName, Username: *row.OwnerUsername}
	}
	for i, role := range roles {
		application.Roles[i] = Role{ID: role.ID, Key: role.Key, Name: role.Name, Description: role.Description}
	}
	return application, nil
}

// AddApplication saves an application with its roles, and returns the ID. A job then sets it up in the sign-in engine. The
// errors are ErrKeyTaken and ErrNoOwner.
func (s *Store) AddApplication(ctx context.Context, application NewApplication, actorID string, now time.Time) (string, error) {
	id := ""
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		err := checkOwner(ctx, queries, application.OwnerID)
		if err != nil {
			return err
		}
		if id, err = queries.AddApplication(ctx, generated.AddApplicationParams{
			Key: application.Key, Name: application.Name, Description: orEmpty(application.Description), Url: application.URL,
			OwnerID: application.OwnerID, RedirectUris: application.RedirectURIs, Pkce: application.PKCE,
			SignatureAlgorithm: application.SignatureAlgorithm, Now: now,
		}); err != nil {
			return err
		}
		if err := addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "application.added", objectType: "application", objectID: id,
			after: map[string]any{
				"key": application.Key, "url": application.URL, "owner_id": application.OwnerID, "redirect_uris": application.RedirectURIs,
				"pkce": application.PKCE, "signature_algorithm": application.SignatureAlgorithm,
			},
		}); err != nil {
			return err
		}
		for _, role := range application.Roles {
			if err := addRole(ctx, queries, id, role, actorID, now); err != nil {
				return err
			}
		}
		return s.addJob(ctx, tx, ApplicationJob{ApplicationID: id})
	})
	if violates(err, "application_key_key") {
		return "", ErrKeyTaken
	}
	if err != nil {
		return "", fmt.Errorf("add an application: %w", err)
	}
	return id, nil
}

func checkOwner(ctx context.Context, queries *generated.Queries, id *string) error {
	if id == nil {
		return nil
	}
	stays, err := staysHere(ctx, queries, *id)
	if err == nil && !stays {
		return ErrNoOwner
	}
	return err
}

func addRole(ctx context.Context, queries *generated.Queries, applicationID string, role NewRole, actorID string, now time.Time) error {
	id, err := queries.AddRole(ctx, generated.AddRoleParams{
		ApplicationID: applicationID, Key: role.Key, Name: role.Name, Description: orEmpty(role.Description), Now: now,
	})
	if err != nil {
		return err
	}
	return addEvent(ctx, queries, event{
		at: now, actorID: &actorID, action: "role.added", objectType: "role", objectID: id,
		after: map[string]any{"application_id": applicationID, "key": role.Key},
	})
}

func violates(err error, constraint string) bool {
	broken, ok := errors.AsType[*pgconn.PgError](err)
	return ok && broken.ConstraintName == constraint
}

// changeApplication locks an application, lets change do its part, and adds the job that passes the result on. Change says
// whether there is anything new. If the application does not exist, the error is ErrNoApplication.
func (s *Store) changeApplication(
	ctx context.Context, id string, change func(*generated.Queries, generated.LockApplicationRow) (changed bool, err error),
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
		if changed, err := change(queries, before); err != nil || !changed {
			return err
		}
		return s.addJob(ctx, tx, ApplicationJob{ApplicationID: id})
	})
	if err != nil {
		return fmt.Errorf("change an application: %w", err)
	}
	return nil
}

// EditApplication changes the settings of an application. Version is the one that whoever makes the change has seen. An
// owner who has left may stay, but cannot be chosen. The errors are ErrNoApplication, ErrApplicationChanged and ErrNoOwner.
func (s *Store) EditApplication(
	ctx context.Context, id string, version time.Time, wanted ApplicationSettings, actorID string, now time.Time,
) error {
	wanted.Description = orEmpty(wanted.Description)
	return s.changeApplication(ctx, id, func(queries *generated.Queries, seen generated.LockApplicationRow) (bool, error) {
		if !seen.UpdatedAt.Equal(version) {
			return false, ErrApplicationChanged
		}
		// The log holds no texts that people write, only that they are new.
		texts := changedTexts(seen.Name, wanted.Name, seen.Description, wanted.Description)
		before, after := map[string]any{}, map[string]any{}
		note := func(changed bool, name string, old, value any) {
			if changed {
				before[name], after[name] = old, value
			}
		}
		newOwner := !equal(seen.OwnerID, wanted.OwnerID)
		note(seen.Url != wanted.URL, "url", seen.Url, wanted.URL)
		note(newOwner, "owner_id", seen.OwnerID, wanted.OwnerID)
		note(!slices.Equal(seen.RedirectUris, wanted.RedirectURIs), "redirect_uris", seen.RedirectUris, wanted.RedirectURIs)
		note(seen.Pkce != wanted.PKCE, "pkce", seen.Pkce, wanted.PKCE)
		note(seen.SignatureAlgorithm != wanted.SignatureAlgorithm, "signature_algorithm", seen.SignatureAlgorithm, wanted.SignatureAlgorithm)
		if len(texts) > 0 {
			after["fields"] = texts
		}
		if len(after) == 0 {
			return false, nil
		}
		if newOwner {
			if err := checkOwner(ctx, queries, wanted.OwnerID); err != nil {
				return false, err
			}
		}
		if err := queries.EditApplication(ctx, generated.EditApplicationParams{
			ID: id, Name: wanted.Name, Description: wanted.Description, Url: wanted.URL, OwnerID: wanted.OwnerID,
			RedirectUris: wanted.RedirectURIs, Pkce: wanted.PKCE, SignatureAlgorithm: wanted.SignatureAlgorithm, Now: now,
		}); err != nil {
			return false, err
		}
		return true, addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "application.changed", objectType: "application", objectID: id, before: before, after: after,
		})
	})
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
	return s.changeApplication(ctx, id, func(queries *generated.Queries, before generated.LockApplicationRow) (bool, error) {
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

// AddRole adds a role to an application. The errors are ErrNoApplication and ErrKeyTaken.
func (s *Store) AddRole(ctx context.Context, applicationID string, role NewRole, actorID string, now time.Time) error {
	err := s.changeApplication(ctx, applicationID, func(queries *generated.Queries, _ generated.LockApplicationRow) (bool, error) {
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

// EditRole changes the texts of a role. Version is the one of the application that whoever makes the change has seen. The
// errors are ErrNoApplication, ErrApplicationChanged and ErrNoRole.
func (s *Store) EditRole(
	ctx context.Context, applicationID, id string, version time.Time, name, description Texts, actorID string, now time.Time,
) error {
	description = orEmpty(description)
	return s.changeApplication(ctx, applicationID, func(queries *generated.Queries, seen generated.LockApplicationRow) (bool, error) {
		before, err := queries.RoleOfApplication(ctx, generated.RoleOfApplicationParams{ID: id, ApplicationID: applicationID})
		if errors.Is(err, pgx.ErrNoRows) {
			return false, ErrNoRole
		}
		if err != nil {
			return false, err
		}
		if !seen.UpdatedAt.Equal(version) {
			return false, ErrApplicationChanged
		}
		changed := changedTexts(before.Name, name, before.Description, description)
		if len(changed) == 0 {
			return false, nil
		}
		if err := queries.EditRole(ctx, generated.EditRoleParams{ID: id, Name: name, Description: description, Now: now}); err != nil {
			return false, err
		}
		if err := queries.TouchApplication(ctx, generated.TouchApplicationParams{ID: applicationID, Now: now}); err != nil {
			return false, err
		}
		return true, addEvent(ctx, queries, event{
			at: now, actorID: &actorID, action: "role.changed", objectType: "role", objectID: id,
			after: map[string]any{"application_id": applicationID, "fields": changed},
		})
	})
}

// NoteClientSecret notes that somebody asks for the client secret of an application, or for a new one. It comes before the
// question to the engine: if the answer gets lost, the log still says why the earlier secret does not work any more. The
// error is ErrNoApplication.
func (s *Store) NoteClientSecret(ctx context.Context, id string, renew bool, actorID string, now time.Time) error {
	return s.changeApplication(ctx, id, func(queries *generated.Queries, _ generated.LockApplicationRow) (bool, error) {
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
	return person.Status != statusLeaving && person.Status != StatusLeft, err
}
