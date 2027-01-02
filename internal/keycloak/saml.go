package keycloak

import (
	"context"
	"errors"
	"net/http"
)

// samlKind is an application that signs in with SAML.
func samlKind(application Application) kind {
	answerTo := ""
	if len(application.RedirectURIs) > 0 {
		answerTo = application.RedirectURIs[0]
	}
	return kind{
		client: clientOf(application, application.EntityID, "saml"),
		attributes: object{
			"saml.server.signature":    "true",
			"saml.assertion.signature": "true",
			"saml.signature.algorithm": "RSA_SHA256",
			// An answer in an address would end up in logs and in the history of the browser.
			"saml.force.post.binding": "true",
			// It may ask without a signature, because the answer goes only to its own addresses.
			"saml.client.signature": "false",
			"saml.encrypt":          "false",
			// Applications that wait for it refuse an assertion without the time of the sign-in.
			"saml.authnstatement": "true",
			// Unless it asks for another form, it learns the username.
			"saml_name_id_format": "username",
			// Where the answer goes if the application does not say it.
			"saml_assertion_consumer_url_post":     answerTo,
			"saml_artifact_binding_url":            answerTo,
			"saml_assertion_consumer_url_redirect": "",
			// The other ways to an assertion. The first one goes around the second factor.
			"saml.allow.ecp.flow": "false",
			// An application can still ask for a code instead of the answer. That goes only to its own addresses too.
			"saml.artifact.binding":              "false",
			"saml_idp_initiated_sso_url_name":    "",
			"saml.useMetadataDescriptorUrl":      "false",
			"saml_idp_initiated_sso_relay_state": "",
			// Where the engine would tell who signs out.
			"saml_single_logout_service_url_post":     "",
			"saml_single_logout_service_url_redirect": "",
			"saml_single_logout_service_url_soap":     "",
			"saml_single_logout_service_url_artifact": "",
		},
		// What applications learn through OIDC from a scope comes from the mappers here, under the same names.
		mappers: []object{
			{
				"name": rolesClaim, "protocol": "saml", "protocolMapper": "saml-role-list-mapper",
				"config": object{"attribute.name": rolesClaim, "attribute.nameformat": "Basic", "single": "true"},
			},
			propertyMapper("preferred_username", "username"),
			propertyMapper("email", "email"),
			propertyMapper("given_name", "firstName"),
			propertyMapper("family_name", "lastName"),
		},
	}
}

// propertyMapper tells an application something about a person.
func propertyMapper(name, property string) object {
	return object{
		"name": name, "protocol": "saml", "protocolMapper": "saml-user-property-mapper",
		"config": object{"attribute.name": name, "attribute.nameformat": "Basic", "user.attribute": property},
	}
}

// SAMLCertificate returns the certificate with which an application checks the answers of the engine, in Base64.
func (s *Service) SAMLCertificate(ctx context.Context) (string, error) {
	own, err := s.signIn(ctx)
	if err != nil {
		return "", err
	}
	var present struct {
		Active map[string]string `json:"active"`
		Keys   []struct {
			ID          string `json:"kid"`
			Certificate string `json:"certificate"`
		} `json:"keys"`
	}
	if err := own.call(ctx, http.MethodGet, "/admin/realms/"+realm+"/keys", nil, &present); err != nil {
		return "", err
	}
	for _, key := range present.Keys {
		if key.ID == present.Active["RS256"] && key.Certificate != "" {
			return key.Certificate, nil
		}
	}
	return "", errors.New("the sign-in engine has no certificate for SAML")
}
