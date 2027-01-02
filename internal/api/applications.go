package api

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

// How long a text can be, in characters.
const (
	maxName        = 100
	maxDescription = 1000
)

// ApplicationEngine is the part of the sign-in engine that signs people in to the applications.
type ApplicationEngine interface {
	// Issuer is the address that an application needs to find it.
	Issuer() string
	ClientSecret(ctx context.Context, id string, renew bool) (config.Secret, error)
	// SAMLCertificate is in Base64.
	SAMLCertificate(ctx context.Context) (string, error)
}

// The engine answers at once, or something is wrong.
const secretTimeout = 20 * time.Second

// Applications manages what people can sign in to through the portal.
type Applications struct {
	logger *slog.Logger
	store  *store.Store
	engine ApplicationEngine
	// language is the one that every text needs.
	language string
	// zone says when a day begins.
	zone *time.Location
	now  func() time.Time
}

// NewApplications returns the applications in the database. The language is the default one of the installation, and
// the zone the one of the organization.
func NewApplications(logger *slog.Logger, db *store.Store, engine ApplicationEngine, language string, zone *time.Location) *Applications {
	return &Applications{logger: logger, store: db, engine: engine, language: language, zone: zone, now: time.Now}
}

// Texts holds one text in several languages.
type Texts map[string]string

// Schema is called by Huma.
func (Texts) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type: huma.TypeObject, AdditionalProperties: &huma.Schema{Type: huma.TypeString},
		Description: "One text in several languages, by language tag",
	}
}

// Application is exported because its name becomes the name of the type in the client.
type Application struct {
	ID         string `json:"id"`
	Key        string `json:"key" doc:"With oidc the application introduces itself with it, as its client ID"`
	Name       Texts  `json:"name"`
	URL        string `json:"url" doc:"Where people open it"`
	Connection string `json:"connection" enum:"oidc,saml,manual" doc:"How it learns who may use it. With manual a person sets that up there, and the portal keeps a task for it."`
	Status     string `json:"status" enum:"active,retired" doc:"Nobody can get access to a retired one, and nobody can sign in there, except with manual"`
	Ready      bool   `json:"ready" doc:"False until everything is set up in the background, after every change, usually for a second"`
}

// ApplicationList is exported for the same reason.
type ApplicationList struct {
	Applications []Application `json:"applications" nullable:"false"`
}

// ApplicationDetails is exported for the same reason.
type ApplicationDetails struct {
	Application
	Description        Texts       `json:"description" doc:"Empty if there is none"`
	Owner              *PersonName `json:"owner,omitempty" doc:"Missing if the application has none"`
	EntityID           string      `json:"entityId,omitempty" doc:"The name with which the application introduces itself. Only with saml."`
	RedirectURIs       []string    `json:"redirectUris" nullable:"false"`
	LogoutURL          string      `json:"logoutUrl,omitempty" doc:"Where the application hears that a session has ended (back-channel logout). Only with oidc. Missing if it has no such address."`
	PKCE               bool        `json:"pkce" doc:"Counts only with oidc"`
	SignatureAlgorithm string      `json:"signatureAlgorithm" enum:"ES256,RS256" doc:"Counts only with oidc. With saml it is always RSA with SHA-256."`
	Issuer             string      `json:"issuer" doc:"The address of the service for signing in, which the application needs"`
	Roles              []Role      `json:"roles" nullable:"false" doc:"In the order in which they were added"`
	Exclusions         []Exclusion `json:"exclusions" nullable:"false" doc:"The roles that nobody may have together with one of this application"`
	ReviewMonths       *int32      `json:"reviewMonths,omitempty" enum:"3,6,12" doc:"The time from one review of the access to the next. Missing if there is no schedule."`
	NextReview         string      `json:"nextReview,omitempty" format:"date" doc:"When the next review begins. Missing if there is no schedule."`
	OpenReview         *OpenReview `json:"openReview,omitempty" doc:"The review that is under way"`
	Version            time.Time   `json:"version" doc:"Changes with every change of the application. The next change sends it back."`
}

// PersonName is exported for the same reason.
type PersonName struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Username    string `json:"username"`
}

// Role is exported for the same reason.
type Role struct {
	ID          string     `json:"id"`
	Key         string     `json:"key" doc:"What the application finds in the claim roles"`
	Name        Texts      `json:"name"`
	Description Texts      `json:"description" doc:"Empty if there is none"`
	Requestable bool       `json:"requestable" doc:"Whether people can ask for it themselves"`
	MaxDays     *int32     `json:"maxDays,omitempty" doc:"The longest time that somebody can ask for. Missing if there is no limit."`
	Critical    bool       `json:"critical" doc:"Whether somebody has to sign in again before they approve a request"`
	Approvers   []Approver `json:"approvers" nullable:"false" doc:"Who decides about a request, one after the other"`
}

// Approver is exported for the same reason.
type Approver struct {
	Kind   string      `json:"kind" enum:"manager,application_owner,person" doc:"Who decides about a request: the manager of whoever would get the role, the owner of the application, or one person"`
	Person *PersonName `json:"person,omitempty" doc:"Only for the kind person"`
}

// ApproverChoice is exported for the same reason.
type ApproverChoice struct {
	Kind     string `json:"kind" enum:"manager,application_owner,person" doc:"Who decides about a request: the manager of whoever would get the role, the owner of the application, or one person"`
	PersonID string `json:"personId,omitempty" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$" doc:"For the kind person, and only for that"`
}

// RoleSettings is exported for the same reason.
type RoleSettings struct {
	Name        Texts            `json:"name" doc:"The default language is required"`
	Description Texts            `json:"description,omitempty" doc:"If there is one, the default language is required"`
	Requestable bool             `json:"requestable" doc:"Whether people can ask for it themselves"`
	MaxDays     *int32           `json:"maxDays,omitempty" minimum:"1" maximum:"3650" doc:"The longest time that somebody can ask for. Missing if there is no limit."`
	Critical    bool             `json:"critical" doc:"Whether somebody has to sign in again before they approve a request"`
	Approvers   []ApproverChoice `json:"approvers" nullable:"false" minItems:"1" maxItems:"5" doc:"Who decides about a request, one after the other. A change counts for new requests only."`
}

// ApplicationSettings is exported for the same reason.
type ApplicationSettings struct {
	Name               Texts    `json:"name" doc:"The default language is required"`
	Description        Texts    `json:"description,omitempty" doc:"If there is one, the default language is required"`
	URL                string   `json:"url" maxLength:"255" doc:"Where people open it. HTTPS, except on the own computer."`
	OwnerID            string   `json:"ownerId,omitempty" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$" doc:"Missing if the application has none"`
	EntityID           string   `json:"entityId,omitempty" maxLength:"255" pattern:"^[!-~]+$" doc:"The name with which the application introduces itself. Required with saml, and only there."`
	RedirectURIs       []string `json:"redirectUris" nullable:"false" maxItems:"20" uniqueItems:"true" doc:"Where people come back to after the sign-in. They match exactly. HTTPS, except on the own computer. None for a manual connection, and otherwise at least one. With saml the first one counts if the application does not say where."`
	LogoutURL          string   `json:"logoutUrl,omitempty" maxLength:"255" doc:"Where the application hears that a session has ended (back-channel logout). Only with oidc. The sign-in engine calls it, so it is always HTTPS. Missing if the application has no such address."`
	PKCE               *bool    `json:"pkce,omitempty" default:"true" doc:"Whether a sign-in without PKCE is refused. Only for old applications it is not. Counts only with oidc."`
	SignatureAlgorithm string   `json:"signatureAlgorithm,omitempty" default:"ES256" enum:"ES256,RS256" doc:"Only old applications need RS256. Counts only with oidc."`
	ReviewMonths       *int32   `json:"reviewMonths,omitempty" enum:"3,6,12" doc:"The time from one review of the access to the next. Missing for no reviews. The first one counts from today."`
}

// NewApplication is exported for the same reason.
type NewApplication struct {
	Key        string `json:"key" minLength:"2" maxLength:"50" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$" doc:"It cannot be changed later"`
	Connection string `json:"connection,omitempty" default:"oidc" enum:"oidc,saml,manual" doc:"How the application learns who may use it. It cannot be changed later."`
	ApplicationSettings
	Roles []NewRole `json:"roles" nullable:"false" minItems:"1" maxItems:"50"`
}

// ApplicationChange is exported for the same reason.
type ApplicationChange struct {
	ApplicationSettings
	Version time.Time `json:"version" doc:"The one that was shown. If the application has changed since, the change is refused."`
}

// NewRole is exported for the same reason.
type NewRole struct {
	Key string `json:"key" minLength:"1" maxLength:"50" pattern:"^[A-Za-z0-9]+([._-][A-Za-z0-9]+)*$" doc:"What the application finds in the claim roles. It cannot be changed later."`
	RoleSettings
}

// RoleChange is exported for the same reason.
type RoleChange struct {
	RoleSettings
	Version time.Time `json:"version" doc:"The one of the application that was shown. If the application has changed since, the change is refused."`
}

// ClientSecret is exported for the same reason.
type ClientSecret struct {
	ClientSecret string `json:"clientSecret" doc:"With it the application proves itself to the service for signing in"`
}

// SAMLCertificate is exported for the same reason.
type SAMLCertificate struct {
	Certificate string    `json:"certificate" doc:"In the format PEM"`
	ValidUntil  time.Time `json:"validUntil"`
}

type (
	samlCertificateOutput struct{ Body SAMLCertificate }
	applicationsOutput    struct{ Body ApplicationList }
	applicationInput      struct {
		ID string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	}
	applicationOutput struct{ Body ApplicationDetails }
	newApplication    struct{ Body NewApplication }
	applicationChange struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body ApplicationChange
	}
	applicationActiveChange struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body ActiveChange
	}
	newRole struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body NewRole
	}
	roleChange struct {
		ID     string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		RoleID string `path:"roleId" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body   RoleChange
	}
	clientSecretOutput struct{ Body ClientSecret }
)

func (s *server) registerApplications() {
	register(s, operation{
		id: "list-applications", method: http.MethodGet, path: "/applications", summary: "All applications, by key",
		permission: permissionAdministrator,
	}, func(ctx context.Context, _ *struct{}) (*applicationsOutput, error) { return s.applications.list(ctx) })
	register(s, operation{
		id: "get-application", method: http.MethodGet, path: "/applications/{id}", summary: "One application with its roles",
		permission: permissionAdministrator, errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, input *applicationInput) (*applicationOutput, error) {
		return s.applications.get(ctx, input.ID)
	})
	register(s, operation{
		id: "add-application", method: http.MethodPost, path: "/applications", summary: "Add an application with its roles",
		permission: permissionAdministrator, status: http.StatusCreated, errors: []int{http.StatusConflict},
	}, func(ctx context.Context, input *newApplication) (*applicationOutput, error) {
		return s.applications.add(ctx, input.Body, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "edit-application", method: http.MethodPut, path: "/applications/{id}", summary: "Change everything but the key and the roles",
		permission: permissionAdministrator, errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *applicationChange) (*applicationOutput, error) {
		return s.applications.edit(ctx, input.ID, input.Body, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "set-application-active", method: http.MethodPut, path: "/applications/{id}/active",
		summary:    "Retire an application, so that nobody can sign in there any more, or take that back. Nothing is deleted.",
		permission: permissionAdministrator, errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, input *applicationActiveChange) (*applicationOutput, error) {
		return s.applications.setActive(ctx, input.ID, input.Body.Active, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "add-role", method: http.MethodPost, path: "/applications/{id}/roles", summary: "Add a role to an application",
		permission: permissionAdministrator, status: http.StatusCreated, errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *newRole) (*applicationOutput, error) {
		return s.applications.addRole(ctx, input.ID, input.Body, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "edit-role", method: http.MethodPut, path: "/applications/{id}/roles/{roleId}", summary: "Change everything about a role but the key",
		permission: permissionAdministrator, errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *roleChange) (*applicationOutput, error) {
		return s.applications.editRole(ctx, input.ID, input.RoleID, input.Body, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "add-exclusion", method: http.MethodPost, path: "/applications/{id}/exclusions",
		summary:    "Say that nobody may have a role together with another one. Nobody loses a role because of that.",
		permission: permissionAdministrator, status: http.StatusCreated, errors: []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *newExclusion) (*applicationOutput, error) {
		return s.applications.addExclusion(ctx, input.ID, input.Body, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "end-exclusion", method: http.MethodDelete, path: "/applications/{id}/exclusions/{exclusionId}",
		summary:    "Allow two roles together again. It works from the application of either of them.",
		permission: permissionAdministrator, status: http.StatusOK, errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, input *exclusionInput) (*applicationOutput, error) {
		return s.applications.endExclusion(ctx, input.ID, input.ExclusionID, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "show-client-secret", method: http.MethodPost, path: "/applications/{id}/client-secret",
		summary:    "The secret of an application. Not a GET, because the log notes who has seen it.",
		permission: permissionAdministrator, errors: []int{http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable},
	}, func(ctx context.Context, input *applicationInput) (*clientSecretOutput, error) {
		return s.applications.clientSecret(ctx, input.ID, false, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "renew-client-secret", method: http.MethodPost, path: "/applications/{id}/client-secret/renewal",
		summary:    "Make another secret for an application. The earlier one stops working at once.",
		permission: permissionAdministrator, errors: []int{http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable},
	}, func(ctx context.Context, input *applicationInput) (*clientSecretOutput, error) {
		return s.applications.clientSecret(ctx, input.ID, true, currentSession(ctx).personID)
	})
	register(s, operation{
		id: "get-saml-certificate", method: http.MethodGet, path: "/saml-certificate",
		summary:    "With it every application that uses SAML checks who signed an answer. It is no secret.",
		permission: permissionAdministrator, errors: []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*samlCertificateOutput, error) {
		return s.applications.samlCertificate(ctx)
	})
}

// list returns all of them at once: they are few, and the interface sorts them in the language of the reader.
func (a *Applications) list(ctx context.Context) (*applicationsOutput, error) {
	entries, err := a.store.Applications(ctx)
	if err != nil {
		return nil, err
	}
	applications := make([]Application, len(entries))
	for i, entry := range entries {
		applications[i] = describeApplication(entry)
	}
	return &applicationsOutput{Body: ApplicationList{Applications: applications}}, nil
}

func (a *Applications) get(ctx context.Context, id string) (*applicationOutput, error) {
	application, err := a.store.Application(ctx, id)
	if err != nil {
		return nil, applicationProblem(err)
	}
	details := ApplicationDetails{
		Application: describeApplication(application.ApplicationEntry), Description: application.Description, EntityID: application.EntityID,
		RedirectURIs: application.RedirectURIs, LogoutURL: application.LogoutURL, PKCE: application.PKCE, SignatureAlgorithm: application.SignatureAlgorithm,
		Issuer: a.engine.Issuer(), Roles: make([]Role, len(application.Roles)), Version: application.Version,
	}
	if application.Owner != nil {
		owner := PersonName(*application.Owner)
		details.Owner = &owner
	}
	if details.Exclusions, err = a.exclusions(ctx, id); err != nil {
		return nil, err
	}
	describeReviews(&details, application)
	for i, role := range application.Roles {
		details.Roles[i] = Role{
			ID: role.ID, Key: role.Key, Name: role.Name, Description: role.Description, Requestable: role.Requestable, MaxDays: role.MaxDays, Critical: role.Critical,
			Approvers: make([]Approver, len(role.Steps)),
		}
		for j, step := range role.Steps {
			details.Roles[i].Approvers[j] = Approver{Kind: step.Kind, Person: nameOf(role.Approvers[j])}
		}
	}
	return &applicationOutput{Body: details}, nil
}

func describeApplication(entry store.ApplicationEntry) Application {
	return Application{ID: entry.ID, Key: entry.Key, Name: entry.Name, URL: entry.URL, Connection: entry.Connection, Status: entry.Status, Ready: entry.Ready}
}

func (a *Applications) add(ctx context.Context, wanted NewApplication, actorID string) (*applicationOutput, error) {
	wrong := a.wrongSettings(wanted.ApplicationSettings)
	if (wanted.Connection == store.ConnectionManual) != (len(wanted.RedirectURIs) == 0) {
		wrong = append(wrong, "body.redirectUris")
	}
	if (wanted.Connection == store.ConnectionSAML) != (wanted.EntityID != "") {
		wrong = append(wrong, "body.entityId")
	}
	if wanted.Connection != store.ConnectionOIDC && wanted.LogoutURL != "" {
		wrong = append(wrong, "body.logoutUrl")
	}
	var keys []string
	for i, role := range wanted.Roles {
		location := fmt.Sprintf("body.roles[%d].", i)
		key := strings.ToLower(role.Key)
		if slices.Contains(keys, key) {
			wrong = append(wrong, location+"key")
		}
		keys = append(keys, key)
		wrong = append(wrong, a.wrongRole(location, role.RoleSettings)...)
	}
	if len(wrong) > 0 {
		return nil, invalid(wrong...)
	}
	if keycloak.IsReserved(wanted.Key) {
		return nil, fail(codeKeyTaken)
	}
	if keycloak.IsReserved(wanted.EntityID) {
		return nil, fail(codeEntityIDTaken)
	}
	now := a.now()
	application := store.NewApplication{
		Key: wanted.Key, Connection: wanted.Connection, ApplicationSettings: a.settingsOf(wanted.ApplicationSettings, now), Roles: make([]store.NewRole, len(wanted.Roles)),
	}
	for i, role := range wanted.Roles {
		application.Roles[i] = store.NewRole{Key: role.Key, RoleSettings: roleSettingsOf(role.RoleSettings)}
	}
	id, err := a.store.AddApplication(ctx, application, actorID, now)
	if wrong, ok := errors.AsType[store.NoApproverError](err); ok {
		return nil, invalid(fmt.Sprintf("body.roles[%d].approvers[%d].personId", wrong.Role, wrong.Step))
	}
	if err != nil {
		return nil, applicationProblem(err)
	}
	return a.get(ctx, id)
}

func (a *Applications) edit(ctx context.Context, id string, wanted ApplicationChange, actorID string) (*applicationOutput, error) {
	if wrong := a.wrongSettings(wanted.ApplicationSettings); len(wrong) > 0 {
		return nil, invalid(wrong...)
	}
	if keycloak.IsReserved(wanted.EntityID) {
		return nil, fail(codeEntityIDTaken)
	}
	now := a.now()
	if err := a.store.EditApplication(ctx, id, wanted.Version, a.settingsOf(wanted.ApplicationSettings, now), actorID, now); err != nil {
		return nil, applicationProblem(err)
	}
	return a.get(ctx, id)
}

func (a *Applications) setActive(ctx context.Context, id string, wanted bool, actorID string) (*applicationOutput, error) {
	if err := a.store.SetApplicationActive(ctx, id, wanted, actorID, a.now()); err != nil {
		return nil, applicationProblem(err)
	}
	return a.get(ctx, id)
}

func (a *Applications) addRole(ctx context.Context, id string, wanted NewRole, actorID string) (*applicationOutput, error) {
	if wrong := a.wrongRole("body.", wanted.RoleSettings); len(wrong) > 0 {
		return nil, invalid(wrong...)
	}
	role := store.NewRole{Key: wanted.Key, RoleSettings: roleSettingsOf(wanted.RoleSettings)}
	if err := a.store.AddRole(ctx, id, role, actorID, a.now()); err != nil {
		return nil, applicationProblem(err)
	}
	return a.get(ctx, id)
}

func (a *Applications) editRole(ctx context.Context, id, roleID string, wanted RoleChange, actorID string) (*applicationOutput, error) {
	if wrong := a.wrongRole("body.", wanted.RoleSettings); len(wrong) > 0 {
		return nil, invalid(wrong...)
	}
	if err := a.store.EditRole(ctx, id, roleID, wanted.Version, roleSettingsOf(wanted.RoleSettings), actorID, a.now()); err != nil {
		return nil, applicationProblem(err)
	}
	return a.get(ctx, id)
}

func (a *Applications) clientSecret(ctx context.Context, id string, renew bool, actorID string) (*clientSecretOutput, error) {
	// To the end, even if the browser no longer waits.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), secretTimeout)
	defer cancel()
	if err := a.store.NoteClientSecret(ctx, id, renew, actorID, a.now()); err != nil {
		return nil, applicationProblem(err)
	}
	secret, err := a.engine.ClientSecret(ctx, id, renew)
	switch {
	case errors.Is(err, keycloak.ErrNotSetUp):
		return nil, fail(codeNotReady)
	case err != nil:
		a.logger.Warn("the sign-in engine did not give the client secret", "application", id, "error", err)
		return nil, fail(codeEngineMissing)
	}
	return &clientSecretOutput{Body: ClientSecret{ClientSecret: secret.Reveal()}}, nil
}

func (a *Applications) settingsOf(wanted ApplicationSettings, now time.Time) store.ApplicationSettings {
	settings := store.ApplicationSettings{
		Name: wanted.Name, Description: wanted.Description, URL: wanted.URL, EntityID: wanted.EntityID, RedirectURIs: wanted.RedirectURIs,
		LogoutURL: wanted.LogoutURL, PKCE: *wanted.PKCE, SignatureAlgorithm: wanted.SignatureAlgorithm,
		ReviewMonths: wanted.ReviewMonths, Today: access.Today(now, a.zone),
	}
	if wanted.OwnerID != "" {
		settings.OwnerID = &wanted.OwnerID
	}
	return settings
}

func roleSettingsOf(wanted RoleSettings) store.RoleSettings {
	settings := store.RoleSettings{
		Name: wanted.Name, Description: wanted.Description, Requestable: wanted.Requestable, MaxDays: wanted.MaxDays, Critical: wanted.Critical,
		Steps: make([]store.Step, len(wanted.Approvers)),
	}
	for i, approver := range wanted.Approvers {
		settings.Steps[i].Kind = approver.Kind
		if approver.PersonID != "" {
			settings.Steps[i].PersonID = &approver.PersonID
		}
	}
	return settings
}

// applicationProblem says what the portal refused. Every other error stays as it is.
func applicationProblem(err error) error {
	if wrong, ok := errors.AsType[store.NoApproverError](err); ok {
		return invalid(fmt.Sprintf("body.approvers[%d].personId", wrong.Step))
	}
	switch {
	case errors.Is(err, store.ErrNoApplication), errors.Is(err, store.ErrNoRole):
		return fail(codeNotFound)
	case errors.Is(err, store.ErrKeyTaken):
		return fail(codeKeyTaken)
	case errors.Is(err, store.ErrEntityIDTaken):
		return fail(codeEntityIDTaken)
	case errors.Is(err, store.ErrEntityID):
		return invalid("body.entityId")
	case errors.Is(err, store.ErrApplicationChanged):
		return fail(codeApplicationChanged)
	case errors.Is(err, store.ErrRedirects):
		return invalid("body.redirectUris")
	case errors.Is(err, store.ErrLogoutURL):
		return invalid("body.logoutUrl")
	case errors.Is(err, store.ErrNoOwner):
		return invalid("body.ownerId")
	}
	return err
}

func (a *Applications) samlCertificate(ctx context.Context) (*samlCertificateOutput, error) {
	ctx, cancel := context.WithTimeout(ctx, secretTimeout)
	defer cancel()
	content, err := a.engine.SAMLCertificate(ctx)
	if err != nil {
		a.logger.Warn("the sign-in engine did not give its certificate", "error", err)
		return nil, fail(codeEngineMissing)
	}
	der, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return nil, fmt.Errorf("read the certificate of the sign-in engine: %w", err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("read the certificate of the sign-in engine: %w", err)
	}
	return &samlCertificateOutput{Body: SAMLCertificate{
		Certificate: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), ValidUntil: certificate.NotAfter.UTC(),
	}}, nil
}

// wrongSettings returns where the settings are wrong in a way that the description of the API cannot check.
func (a *Applications) wrongSettings(wanted ApplicationSettings) []string {
	wrong := a.wrongTexts("body.", wanted.Name, wanted.Description)
	if !isWebAddress(wanted.URL) {
		wrong = append(wrong, "body.url")
	}
	if wanted.LogoutURL != "" && !isServerAddress(wanted.LogoutURL) {
		wrong = append(wrong, "body.logoutUrl")
	}
	for i, address := range wanted.RedirectURIs {
		if !isWebAddress(address) {
			wrong = append(wrong, fmt.Sprintf("body.redirectUris[%d]", i))
		}
	}
	return wrong
}

func (a *Applications) wrongRole(location string, wanted RoleSettings) []string {
	wrong := a.wrongTexts(location, wanted.Name, wanted.Description)
	for i, approver := range wanted.Approvers {
		if (approver.Kind == access.ApproverPerson) != (approver.PersonID != "") {
			wrong = append(wrong, fmt.Sprintf("%sapprovers[%d].personId", location, i))
		}
	}
	return wrong
}

func (a *Applications) wrongTexts(location string, name, description Texts) []string {
	var wrong []string
	if !a.isName(name) {
		wrong = append(wrong, location+"name")
	}
	if !a.isDescription(description) {
		wrong = append(wrong, location+"description")
	}
	return wrong
}

func (a *Applications) isName(texts Texts) bool {
	return a.areTexts(texts, maxName, func(sign rune) bool { return !unicode.IsControl(sign) })
}

func (a *Applications) isDescription(texts Texts) bool {
	return len(texts) == 0 || a.areTexts(texts, maxDescription, func(sign rune) bool { return !unicode.IsControl(sign) || sign == '\n' })
}

// The same tags as for the language of a person. More of them than there are languages would only fill the database.
var languageTag = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

const maxLanguages = 50

// areTexts says whether the default language is there, and whether every text is one.
func (a *Applications) areTexts(texts Texts, longest int, allowed func(rune) bool) bool {
	if _, ok := texts[a.language]; !ok || len(texts) > maxLanguages {
		return false
	}
	for tag, text := range texts {
		if len(tag) > 35 || !languageTag.MatchString(tag) || !utf8.ValidString(text) || strings.TrimSpace(text) != text || text == "" ||
			utf8.RuneCountInString(text) > longest || strings.ContainsFunc(text, func(sign rune) bool { return !allowed(sign) }) {
			return false
		}
	}
	return true
}

// The engine stores no longer address, and answers with an error.
const maxAddress = 255

// webAddress has only the signs that may be in an address, so that the engine accepts it: no star, which it reads as
// "anything", no "#", because what follows never reaches a server, and no name in front of the host.
var webAddress = regexp.MustCompile(
	`^https?://[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]+)?([/?]([A-Za-z0-9._~!$&'()+,;=:@/?-]|%[0-9A-Fa-f]{2})*)?$`)

// isWebAddress says whether a browser may be sent there: with HTTPS, except on the own computer.
func isWebAddress(address string) bool {
	if len(address) > maxAddress || !webAddress.MatchString(address) {
		return false
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return false
	}
	if port := parsed.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return false
		}
	}
	return parsed.Scheme == "https" || parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1"
}

// isServerAddress says whether the sign-in engine may send a message there. The own computer would be that of the engine.
func isServerAddress(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && isWebAddress(address) && parsed.Scheme == "https" && isOtherHost(parsed.Hostname())
}

// The last part of a name that programs read as an IP address, also in short forms like 127.1 and 0x7f000001.
var numberAtEnd = regexp.MustCompile(`(^|\.)([0-9]+|0x[0-9a-f]*)$`)

// isOtherHost refuses what only leads to the computer itself or to its neighbors without a router, where clouds keep
// secrets. Private networks are allowed, because applications are there. Where a name leads is not checked.
func isOtherHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if !numberAtEnd.MatchString(host) {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsGlobalUnicast() && ip.As4()[0] != 0
}
