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
	// Key names the application in the portal, and the groups of its roles. With OIDC the application introduces itself
	// with it too.
	Key string
	// EntityID is the name with which the application introduces itself if it uses SAML. With OIDC it is empty.
	EntityID string
	// Enabled says whether anybody can sign in there.
	Enabled bool
	// URL is where people open it.
	URL          string
	RedirectURIs []string
	// LogoutURL is where the engine tells the application that a session has ended, or empty. Only for OIDC.
	LogoutURL string
	// PKCE says whether the engine refuses a sign-in without it. Only for OIDC.
	PKCE bool
	// SignatureAlgorithm is the one of its tokens. Only for OIDC.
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

// kind is what the engine must have for an application besides its roles.
type kind struct {
	client, attributes object
	scopes             []string
	mappers            []object
}

func kindOf(application Application) kind {
	if application.EntityID != "" {
		return samlKind(application)
	}
	return oidcKind(application)
}

// clientOf returns what does not depend on how the application is connected.
func clientOf(application Application, id, protocol string) object {
	return object{
		"clientId":                  id,
		"protocol":                  protocol,
		"enabled":                   application.Enabled,
		"bearerOnly":                false,
		"standardFlowEnabled":       true,
		"implicitFlowEnabled":       false,
		"directAccessGrantsEnabled": false,
		"serviceAccountsEnabled":    false,
		"consentRequired":           false,
		"frontchannelLogout":        false,
		// Otherwise it would learn the roles in every other application.
		"fullScopeAllowed": false,
		"baseUrl":          application.URL,
		// The engine would send messages about people there, and with SAML even an answer.
		"adminUrl":     "",
		"redirectUris": list(slices.Sorted(slices.Values(application.RedirectURIs))),
		"webOrigins":   []any{},
	}
}

func oidcKind(application Application) kind {
	client := clientOf(application, application.Key, "openid-connect")
	client["publicClient"] = false
	// The engine makes the secret.
	client["clientAuthenticatorType"] = "client-secret"
	challenge := "" // Both are accepted, with and without.
	if application.PKCE {
		challenge = "S256"
	}
	return kind{
		client: client,
		attributes: object{
			"pkce.code.challenge.method":       challenge,
			"access.token.signed.response.alg": application.SignatureAlgorithm,
			"id.token.signed.response.alg":     application.SignatureAlgorithm,
			// After signing out: the same addresses, and the start page.
			"post.logout.redirect.uris": "+##" + application.URL,
			"backchannel.logout.url":    application.LogoutURL,
			// The message names the session, because some applications know it only by that.
			"backchannel.logout.session.required": "true",
			// The other ways to a token.
			"oauth2.device.authorization.grant.enabled": "false",
			"oidc.ciba.grant.enabled":                   "false",
			"standard.token.exchange.enabled":           "false",
		},
		scopes:  signInScopes,
		mappers: []object{rolesMapper(application.Key)},
	}
}

func (s *Service) setUpClient(ctx context.Context, own *session, application Application) error {
	kind := kindOf(application)
	wanted, name := kind.client, kind.client["clientId"]
	path := clients + "/" + application.ID
	var present object
	err := own.call(ctx, http.MethodGet, path, nil, &present)
	if err == nil && !application.Enabled && present["enabled"] == true && present["clientId"] != name {
		// Nobody may get in any more, also if the engine refuses the new name.
		err = own.call(ctx, http.MethodPut, path, object{"clientId": present["clientId"], "enabled": false}, nil)
		present["enabled"] = false
	}
	if (err == nil || isStatus(err, http.StatusNotFound)) && IsReserved(application.EntityID) {
		return ErrForeign
	}
	if isStatus(err, http.StatusNotFound) {
		wanted["id"] = application.ID
		wanted["attributes"] = kind.attributes
		// Only a new application takes them from here.
		wanted["defaultClientScopes"] = list(kind.scopes)
		wanted["optionalClientScopes"] = []string{}
		wanted["protocolMappers"] = kind.mappers
		err = own.call(ctx, http.MethodPost, clients, wanted, nil)
		if !isStatus(err, http.StatusConflict) {
			if err == nil {
				s.logger.Info("added an application to the sign-in engine", "client", name)
			}
			return err
		}
		// Another job for this application may have been faster. Otherwise it is not ours.
		for _, one := range []string{"id", "defaultClientScopes", "optionalClientScopes", "protocolMappers"} {
			delete(wanted, one)
		}
		if missing := own.call(ctx, http.MethodGet, path, nil, &present); isStatus(missing, http.StatusNotFound) {
			return fmt.Errorf("%w: %w", ErrForeign, err)
		} else {
			err = missing
		}
	}
	if err != nil {
		return err
	}
	if err := s.correctClient(ctx, own, present, wanted, kind.attributes, kind.scopes); isStatus(err, http.StatusConflict) && present["clientId"] != name {
		// Without a new name it is only another job for this application that was faster.
		return fmt.Errorf("%w: %w", ErrForeign, err)
	} else if err != nil {
		return err
	}
	if err := s.correctMappers(ctx, own, present, kind.mappers); err != nil {
		return err
	}
	return s.removeForeignRoles(ctx, own, path, name)
}

// removeForeignRoles takes the roles from an application that somebody has let it see by hand. With SAML it would learn
// them by their names alone, and could take one for its own.
func (s *Service) removeForeignRoles(ctx context.Context, own *session, client string, name any) error {
	var present struct {
		Realm   []object `json:"realmMappings"`
		Clients map[string]struct {
			ID    string   `json:"id"`
			Roles []object `json:"mappings"`
		} `json:"clientMappings"`
	}
	path := client + "/scope-mappings"
	if err := own.call(ctx, http.MethodGet, path, nil, &present); err != nil {
		return err
	}
	foreign := map[string][]object{"/realm": present.Realm}
	for _, other := range present.Clients {
		foreign["/clients/"+other.ID] = other.Roles
	}
	for from, roles := range foreign {
		if len(roles) == 0 {
			continue
		}
		if err := own.call(ctx, http.MethodDelete, path+from, roles, nil); err != nil {
			return err
		}
		s.logger.Info("removed roles that an application could see in the sign-in engine", "client", name, "roles", len(roles))
	}
	return nil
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

// correctMappers leaves an application exactly these mappers. Another one could tell it more about people.
func (s *Service) correctMappers(ctx context.Context, own *session, client object, wanted []object) error {
	path := fmt.Sprintf("%s/%s/protocol-mappers/models", clients, client["id"])
	all, _ := client["protocolMappers"].([]any)
	missing := slices.Clone(wanted)
	for _, one := range all {
		mapper, _ := one.(object)
		if i := slices.IndexFunc(missing, func(wanted object) bool { return isMapper(mapper, wanted) }); i >= 0 {
			missing = slices.Delete(missing, i, i+1)
			continue
		}
		if err := own.call(ctx, http.MethodDelete, fmt.Sprintf("%s/%s", path, mapper["id"]), nil, nil); err != nil {
			return err
		}
		s.logger.Info("removed a mapper of an application in the sign-in engine", "client", client["clientId"], "mapper", mapper["name"])
	}
	for _, mapper := range missing {
		if err := own.call(ctx, http.MethodPost, path, mapper, nil); err != nil {
			return err
		}
	}
	return nil
}

func isMapper(present, wanted object) bool {
	have, _ := present["config"].(object)
	config, _ := wanted["config"].(object)
	return present["protocolMapper"] == wanted["protocolMapper"] && present["name"] == wanted["name"] &&
		len(have) == len(config) && len(different(have, config)) == 0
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
	if err == nil && present["composite"] == true {
		// Somebody has put other roles into it by hand. Whoever has this one would have them too, without a decision.
		var inside []object
		if err = own.call(ctx, http.MethodGet, path+"/composites", nil, &inside); err == nil {
			err = own.call(ctx, http.MethodDelete, path+"/composites", inside, nil)
		}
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
