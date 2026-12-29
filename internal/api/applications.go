package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

// How long a text can be, in characters.
const (
	maxName        = 100
	maxDescription = 1000
)

// Applications manages what people can sign in to through the portal.
type Applications struct {
	store *store.Store
	// language is the one that every text needs.
	language string
	now      func() time.Time
}

// NewApplications returns the applications in the database. The language is the default one of the installation.
func NewApplications(db *store.Store, language string) *Applications {
	return &Applications{store: db, language: language, now: time.Now}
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
	ID     string `json:"id"`
	Key    string `json:"key" doc:"The name with which the application introduces itself, its client ID"`
	Name   Texts  `json:"name"`
	URL    string `json:"url" doc:"Where people open it"`
	Status string `json:"status" enum:"active,retired"`
	Ready  bool   `json:"ready" doc:"False until everything is set up in the background, usually for a second"`
}

// ApplicationList is exported for the same reason.
type ApplicationList struct {
	Applications []Application `json:"applications" nullable:"false"`
}

// ApplicationDetails is exported for the same reason.
type ApplicationDetails struct {
	Application
	Description        Texts     `json:"description" doc:"Empty if there is none"`
	Owner              *Owner    `json:"owner,omitempty" doc:"Missing if the application has none"`
	RedirectURIs       []string  `json:"redirectUris" nullable:"false"`
	PKCE               bool      `json:"pkce"`
	SignatureAlgorithm string    `json:"signatureAlgorithm" enum:"ES256,RS256"`
	Roles              []Role    `json:"roles" nullable:"false" doc:"In the order in which they were added"`
	Version            time.Time `json:"version" doc:"Changes with every change of the application. The next change sends it back."`
}

// Owner is exported for the same reason.
type Owner struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Username    string `json:"username"`
}

// Role is exported for the same reason.
type Role struct {
	ID          string `json:"id"`
	Key         string `json:"key" doc:"What the application finds in the claim roles"`
	Name        Texts  `json:"name"`
	Description Texts  `json:"description" doc:"Empty if there is none"`
}

// NewApplication is exported for the same reason.
type NewApplication struct {
	Key                string    `json:"key" minLength:"2" maxLength:"50" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$" doc:"It cannot be changed later"`
	Name               Texts     `json:"name" doc:"The default language is required"`
	Description        Texts     `json:"description,omitempty" doc:"If there is one, the default language is required"`
	URL                string    `json:"url" maxLength:"255" doc:"Where people open it. HTTPS, except on the own computer."`
	OwnerID            string    `json:"ownerId,omitempty" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$" doc:"Missing if the application has none"`
	RedirectURIs       []string  `json:"redirectUris" nullable:"false" minItems:"1" maxItems:"20" uniqueItems:"true" doc:"Where people come back to after the sign-in. They match exactly. HTTPS, except on the own computer."`
	PKCE               *bool     `json:"pkce,omitempty" default:"true" doc:"Whether a sign-in without PKCE is refused. Only for old applications it is not."`
	SignatureAlgorithm string    `json:"signatureAlgorithm,omitempty" default:"ES256" enum:"ES256,RS256" doc:"Only old applications need RS256"`
	Roles              []NewRole `json:"roles" nullable:"false" minItems:"1" maxItems:"50"`
}

// NewRole is exported for the same reason.
type NewRole struct {
	Key         string `json:"key" minLength:"1" maxLength:"50" pattern:"^[A-Za-z0-9]+([._-][A-Za-z0-9]+)*$" doc:"What the application finds in the claim roles. It cannot be changed later."`
	Name        Texts  `json:"name" doc:"The default language is required"`
	Description Texts  `json:"description,omitempty" doc:"If there is one, the default language is required"`
}

type (
	applicationsOutput struct{ Body ApplicationList }
	applicationInput   struct {
		ID string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	}
	applicationOutput struct{ Body ApplicationDetails }
	newApplication    struct{ Body NewApplication }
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
	if errors.Is(err, store.ErrNoApplication) {
		return nil, fail(codeNotFound)
	}
	if err != nil {
		return nil, err
	}
	details := ApplicationDetails{
		Application: describeApplication(application.ApplicationEntry), Description: application.Description,
		RedirectURIs: application.RedirectURIs, PKCE: application.PKCE, SignatureAlgorithm: application.SignatureAlgorithm,
		Roles: make([]Role, len(application.Roles)), Version: application.Version,
	}
	if application.Owner != nil {
		owner := Owner(*application.Owner)
		details.Owner = &owner
	}
	for i, role := range application.Roles {
		details.Roles[i] = Role{ID: role.ID, Key: role.Key, Name: role.Name, Description: role.Description}
	}
	return &applicationOutput{Body: details}, nil
}

func describeApplication(entry store.ApplicationEntry) Application {
	return Application{ID: entry.ID, Key: entry.Key, Name: entry.Name, URL: entry.URL, Status: entry.Status, Ready: entry.Ready}
}

func (a *Applications) add(ctx context.Context, wanted NewApplication, actorID string) (*applicationOutput, error) {
	if wrong := a.wrongIn(wanted); len(wrong) > 0 {
		problem := fail(codeInvalid)
		problem.Errors = wrong
		return nil, problem
	}
	if keycloak.IsReserved(wanted.Key) {
		return nil, fail(codeKeyTaken)
	}
	application := store.NewApplication{
		Key: wanted.Key, Name: wanted.Name, Description: wanted.Description, URL: wanted.URL, RedirectURIs: wanted.RedirectURIs,
		PKCE: *wanted.PKCE, SignatureAlgorithm: wanted.SignatureAlgorithm, Roles: make([]store.NewRole, len(wanted.Roles)),
	}
	if wanted.OwnerID != "" {
		application.OwnerID = &wanted.OwnerID
	}
	for i, role := range wanted.Roles {
		application.Roles[i] = store.NewRole{Key: role.Key, Name: role.Name, Description: role.Description}
	}
	id, err := a.store.AddApplication(ctx, application, actorID, a.now())
	switch {
	case errors.Is(err, store.ErrKeyTaken):
		return nil, fail(codeKeyTaken)
	case errors.Is(err, store.ErrNoOwner):
		return nil, invalid("body.ownerId")
	case err != nil:
		return nil, err
	}
	return a.get(ctx, id)
}

// wrongIn returns what the description of the API cannot check.
func (a *Applications) wrongIn(wanted NewApplication) []InputError {
	var wrong []InputError
	check := func(right bool, location string) {
		if !right {
			wrong = append(wrong, InputError{Location: location})
		}
	}
	check(a.isName(wanted.Name), "body.name")
	check(a.isDescription(wanted.Description), "body.description")
	check(isWebAddress(wanted.URL), "body.url")
	for i, address := range wanted.RedirectURIs {
		check(isWebAddress(address), fmt.Sprintf("body.redirectUris[%d]", i))
	}
	var keys []string
	for i, role := range wanted.Roles {
		location := fmt.Sprintf("body.roles[%d].", i)
		key := strings.ToLower(role.Key)
		check(!slices.Contains(keys, key), location+"key")
		keys = append(keys, key)
		check(a.isName(role.Name), location+"name")
		check(a.isDescription(role.Description), location+"description")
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
