package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aafeher/gopura/internal/store/generated"
)

var (
	// ErrNoApplication means that no application has this ID.
	ErrNoApplication = errors.New("no such application")
	// ErrKeyTaken means that another application has this key.
	ErrKeyTaken = errors.New("another application has this key")
	// ErrNoOwner means that nobody has the ID of the owner, or that they have left.
	ErrNoOwner = errors.New("no such owner")
)

// Texts holds one text in several languages, by language tag.
type Texts = map[string]string

// NewApplication is an application that is added, with its roles.
type NewApplication struct {
	Key               string
	Name, Description Texts
	URL               string
	// OwnerID is nil if the application has none.
	OwnerID            *string
	RedirectURIs       []string
	PKCE               bool
	SignatureAlgorithm string
	Roles              []NewRole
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
	// Ready says whether the sign-in engine knows the application and all its roles.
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
	// Version changes with every change of the application.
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
			ID: row.ID, Key: row.Key, Name: row.Name, URL: row.Url, Status: row.Status, Ready: row.KeycloakClientID != nil,
		},
		Description: row.Description, RedirectURIs: row.RedirectUris, PKCE: row.Pkce, SignatureAlgorithm: row.SignatureAlgorithm,
		Roles: make([]Role, len(roles)), Version: row.UpdatedAt,
	}
	if row.OwnerID != nil {
		application.Owner = &Owner{ID: *row.OwnerID, DisplayName: *row.OwnerName, Username: *row.OwnerUsername}
	}
	for i, role := range roles {
		application.Roles[i] = Role{ID: role.ID, Key: role.Key, Name: role.Name, Description: role.Description}
		application.Ready = application.Ready && role.KeycloakGroupID != nil
	}
	return application, nil
}

// AddApplication saves an application with its roles, and returns the ID. A job then sets it up in the sign-in engine. The
// errors are ErrKeyTaken and ErrNoOwner.
func (s *Store) AddApplication(ctx context.Context, application NewApplication, actorID string, now time.Time) (string, error) {
	id := ""
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if application.OwnerID != nil {
			if stays, err := staysHere(ctx, queries, *application.OwnerID); err != nil {
				return err
			} else if !stays {
				return ErrNoOwner
			}
		}
		var err error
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
			roleID, err := queries.AddRole(ctx, generated.AddRoleParams{
				ApplicationID: id, Key: role.Key, Name: role.Name, Description: orEmpty(role.Description), Now: now,
			})
			if err != nil {
				return err
			}
			if err := addEvent(ctx, queries, event{
				at: now, actorID: &actorID, action: "role.added", objectType: "role", objectID: roleID,
				after: map[string]any{"application_id": id, "key": role.Key},
			}); err != nil {
				return err
			}
		}
		return s.addJob(ctx, tx, ApplicationJob{ApplicationID: id})
	})
	if broken, ok := errors.AsType[*pgconn.PgError](err); ok && broken.ConstraintName == "application_key_key" {
		return "", ErrKeyTaken
	}
	if err != nil {
		return "", fmt.Errorf("add an application: %w", err)
	}
	return id, nil
}

// ApplicationIsSetUp notes that the sign-in engine knows an application. The groups are by the ID of their role.
func (s *Store) ApplicationIsSetUp(ctx context.Context, id, client string, groups map[string]string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := queries.NoteClient(ctx, generated.NoteClientParams{ID: id, KeycloakClientID: client}); err != nil {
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
