package keycloak

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/aafeher/gopura/internal/config"
)

const (
	clients = "/admin/realms/" + realm + "/clients"
	groups  = "/admin/realms/" + realm + "/groups"
	// roleAttribute marks the group of a role with the ID of the role, so that nobody takes one for ours by its name.
	roleAttribute = "gopura.role"
	// rolesClaim is where an application finds the roles of a person.
	rolesClaim = "roles"
)

// ErrNotSetUp means that the engine does not know the application yet.
var ErrNotSetUp = errors.New("the sign-in engine does not know the application")

// ErrForeign means that somebody else has put something into the engine under the name that an application needs.
var ErrForeign = errors.New("the sign-in engine has something else with this name")

// Application is an application where people sign in.
type Application struct {
	// ID is the one in the portal. The engine uses it too.
	ID string
	// Key is the name with which the application introduces itself.
	Key string
	// Enabled says whether anybody can sign in there.
	Enabled bool
	// URL is where people open it.
	URL          string
	RedirectURIs []string
	// PKCE says whether the engine refuses a sign-in without it.
	PKCE bool
	// SignatureAlgorithm is the one of its tokens.
	SignatureAlgorithm string
	Roles              []Role
}

// Role is a role of an application.
type Role struct {
	ID, Key string
}

// Names of clients that the engine makes in every realm.
var builtInClients = []string{"account", "account-console", "admin-cli", "broker", "realm-management", "security-admin-console"}

// IsReserved says whether an application cannot have this key, because the engine or the portal needs it.
func IsReserved(key string) bool {
	return slices.Contains(builtInClients, key) || key == realm || strings.HasPrefix(key, realm+"-")
}

// SetUpApplication makes an application, its roles and their groups as they must be, and returns the ID of the client, and
// those of the groups by the ID of the role. It can be repeated, also after it stopped halfway. It takes nothing that
// somebody else has made: then the error is ErrForeign.
func (s *Service) SetUpApplication(ctx context.Context, application Application) (client string, groupIDs map[string]string, err error) {
	if IsReserved(application.Key) {
		return "", nil, ErrForeign
	}
	own, err := s.signIn(ctx)
	if err != nil {
		return "", nil, err
	}
	if err := s.setUpClient(ctx, own, application); err != nil {
		return "", nil, err
	}
	groupIDs = make(map[string]string, len(application.Roles))
	for _, role := range application.Roles {
		if groupIDs[role.ID], err = setUpRole(ctx, own, application, role); err != nil {
			return "", nil, err
		}
	}
	return application.ID, groupIDs, nil
}

// Issuer returns the address under which applications find the sign-in engine. Its tokens carry it too.
func (s *Service) Issuer() string {
	return s.issuer
}

// ClientSecret returns the secret with which an application proves itself. With renew it is a new one, and the earlier one
// stops working at once. The error is ErrNotSetUp if the engine does not know the application yet.
func (s *Service) ClientSecret(ctx context.Context, id string, renew bool) (config.Secret, error) {
	own, err := s.signIn(ctx)
	if err != nil {
		return config.Secret{}, err
	}
	method := http.MethodGet
	if renew {
		method = http.MethodPost
	}
	var secret struct {
		Value string `json:"value"`
	}
	err = own.call(ctx, method, clients+"/"+url.PathEscape(id)+"/client-secret", nil, &secret)
	if isStatus(err, http.StatusNotFound) {
		return config.Secret{}, ErrNotSetUp
	}
	if err == nil && secret.Value == "" {
		err = errors.New("the sign-in engine has no secret for the application")
	}
	return config.NewSecret(secret.Value), err
}

func (s *Service) setUpClient(ctx context.Context, own *session, application Application) error {
	redirects := slices.Sorted(slices.Values(application.RedirectURIs))
	wanted := object{
		"clientId":                  application.Key,
		"protocol":                  "openid-connect",
		"enabled":                   application.Enabled,
		"publicClient":              false,
		"bearerOnly":                false,
		"standardFlowEnabled":       true,
		"implicitFlowEnabled":       false,
		"directAccessGrantsEnabled": false,
		"serviceAccountsEnabled":    false,
		"consentRequired":           false,
		"frontchannelLogout":        false,
		// Otherwise its tokens would carry the roles of every other application.
		"fullScopeAllowed": false,
		"baseUrl":          application.URL,
		"redirectUris":     list(redirects),
		"webOrigins":       []any{},
		// The engine makes the secret.
		"clientAuthenticatorType": "client-secret",
	}
	challenge := "" // Both are accepted, with and without.
	if application.PKCE {
		challenge = "S256"
	}
	attributes := object{
		"pkce.code.challenge.method":       challenge,
		"access.token.signed.response.alg": application.SignatureAlgorithm,
		"id.token.signed.response.alg":     application.SignatureAlgorithm,
		// After signing out: the same addresses, and the start page.
		"post.logout.redirect.uris": "+##" + application.URL,
		// The other ways to a token.
		"oauth2.device.authorization.grant.enabled": "false",
		"oidc.ciba.grant.enabled":                   "false",
		"standard.token.exchange.enabled":           "false",
	}
	mapper := rolesMapper(application.Key)
	path := clients + "/" + application.ID
	var present object
	err := own.call(ctx, http.MethodGet, path, nil, &present)
	if isStatus(err, http.StatusNotFound) {
		wanted["id"] = application.ID
		wanted["attributes"] = attributes
		// Only a new application takes them from here.
		wanted["defaultClientScopes"] = signInScopes
		wanted["optionalClientScopes"] = []string{}
		wanted["protocolMappers"] = []object{mapper}
		err = own.call(ctx, http.MethodPost, clients, wanted, nil)
		if !isStatus(err, http.StatusConflict) {
			if err == nil {
				s.logger.Info("added an application to the sign-in engine", "client", application.Key)
			}
			return err
		}
		// Another job for this application may have been faster. Otherwise it is not ours.
		delete(wanted, "id")
		if missing := own.call(ctx, http.MethodGet, path, nil, &present); isStatus(missing, http.StatusNotFound) {
			return fmt.Errorf("%w: %w", ErrForeign, err)
		} else {
			err = missing
		}
	}
	if err != nil {
		return err
	}
	if err := s.correctClient(ctx, own, present, wanted, attributes); err != nil {
		return err
	}
	return s.correctMappers(ctx, own, present, mapper)
}

// rolesMapper puts the roles of a person in this application, and in no other one, into every token.
func rolesMapper(key string) object {
	return object{
		"name": rolesClaim, "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-client-role-mapper",
		"config": object{
			"usermodel.clientRoleMapping.clientId": key,
			"claim.name":                           rolesClaim, "jsonType.label": "String", "multivalued": "true",
			"id.token.claim": "true", "access.token.claim": "true", "userinfo.token.claim": "true", "introspection.token.claim": "true",
		},
	}
}

// correctMappers leaves an application exactly this mapper. Another one could tell it more about people.
func (s *Service) correctMappers(ctx context.Context, own *session, client, wanted object) error {
	path := fmt.Sprintf("%s/%s/protocol-mappers/models", clients, client["id"])
	all, _ := client["protocolMappers"].([]any)
	found := false
	for _, one := range all {
		mapper, _ := one.(object)
		have, _ := mapper["config"].(object)
		if !found && mapper["protocolMapper"] == wanted["protocolMapper"] && mapper["name"] == wanted["name"] &&
			len(have) == len(wanted["config"].(object)) && len(different(have, wanted["config"].(object))) == 0 {
			found = true
			continue
		}
		if err := own.call(ctx, http.MethodDelete, fmt.Sprintf("%s/%s", path, mapper["id"]), nil, nil); err != nil {
			return err
		}
		s.logger.Info("removed a mapper of an application in the sign-in engine", "client", client["clientId"], "mapper", mapper["name"])
	}
	if found {
		return nil
	}
	return own.call(ctx, http.MethodPost, path, wanted, nil)
}

// setUpRole makes a role and its group, and returns the ID of the group. Whoever is in the group has the role.
func setUpRole(ctx context.Context, own *session, application Application, role Role) (string, error) {
	roles := clients + "/" + application.ID + "/roles"
	path := roles + "/" + url.PathEscape(role.Key)
	var present object
	err := own.call(ctx, http.MethodGet, path, nil, &present)
	if isStatus(err, http.StatusNotFound) {
		if err := own.call(ctx, http.MethodPost, roles, object{"name": role.Key}, nil); err != nil {
			return "", err
		}
		err = own.call(ctx, http.MethodGet, path, nil, &present)
	}
	if err != nil {
		return "", err
	}
	// No key contains a colon, so the name is unique.
	name := application.Key + ":" + role.Key
	group, err := own.groupOf(ctx, name, role.ID)
	if err == nil && group == "" {
		if err := own.call(ctx, http.MethodPost, groups, object{"name": name, "attributes": object{roleAttribute: []string{role.ID}}}, nil); err != nil {
			return "", err
		}
		group, err = own.groupOf(ctx, name, role.ID)
	}
	if err != nil {
		return "", err
	}
	if group == "" {
		return "", errors.New("a group is missing that was just there")
	}
	return group, own.call(ctx, http.MethodPost, groups+"/"+group+"/role-mappings/clients/"+application.ID, []object{present}, nil)
}

// JoinRole gives somebody a role of an application that is set up, by putting them into its group. The next token has it.
// Whoever calls it has decided and logged that before. It can be repeated. The errors are ErrNotSetUp and ErrNoAccount.
func (s *Service) JoinRole(ctx context.Context, userID, applicationKey string, role Role) error {
	own, err := s.signIn(ctx)
	if err != nil {
		return err
	}
	group, err := own.groupOf(ctx, applicationKey+":"+role.Key, role.ID)
	if err != nil {
		return err
	}
	if group == "" {
		return ErrNotSetUp
	}
	err = own.call(ctx, http.MethodPut, users+"/"+url.PathEscape(userID)+"/groups/"+group, nil, nil)
	if isStatus(err, http.StatusNotFound) {
		return ErrNoAccount
	}
	return err
}

// LeaveRole takes a role from somebody, and signs them out everywhere, so that no session still has it. It can be repeated.
// The error is ErrNoAccount if there is nobody who could have the role.
func (s *Service) LeaveRole(ctx context.Context, userID, applicationKey string, role Role) error {
	own, err := s.signIn(ctx)
	if err != nil {
		return err
	}
	group, err := own.groupOf(ctx, applicationKey+":"+role.Key, role.ID)
	if err != nil {
		return err
	}
	user := users + "/" + url.PathEscape(userID)
	if group != "" {
		err = own.call(ctx, http.MethodDelete, user+"/groups/"+group, nil, nil)
	}
	if err == nil {
		// Afterwards, so that no session begins in between.
		err = own.call(ctx, http.MethodPost, user+"/logout", nil, nil)
	}
	if isStatus(err, http.StatusNotFound) {
		return ErrNoAccount
	}
	return err
}

// groupOf returns the ID of the group of a role, or "" if there is none. A group with the same name that is not ours is an
// error: its members would get the role without a decision.
func (s *session) groupOf(ctx context.Context, name, roleID string) (string, error) {
	var found []struct {
		ID         string              `json:"id"`
		Name       string              `json:"name"`
		Attributes map[string][]string `json:"attributes"`
	}
	query := url.Values{"search": {name}, "exact": {"true"}, "briefRepresentation": {"false"}}
	if err := s.call(ctx, http.MethodGet, groups+"?"+query.Encode(), nil, &found); err != nil {
		return "", err
	}
	for _, group := range found {
		if group.Name != name {
			continue
		}
		if !slices.Equal(group.Attributes[roleAttribute], []string{roleID}) {
			return "", fmt.Errorf("%w: the group %s", ErrForeign, name)
		}
		return group.ID, nil
	}
	return "", nil
}

func list(texts []string) []any {
	values := make([]any, len(texts))
	for i, text := range texts {
		values[i] = text
	}
	return values
}
