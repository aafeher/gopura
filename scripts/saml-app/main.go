// The test application signs people in with SAML, as an application that Gopura does not know would: a library reads the
// metadata, asks, and checks the answer. Whoever has no role does not get in. Only for web/e2e/saml.spec.ts: it keeps no
// session, so it is no model for an application.
package main

import (
	"context"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/crewjam/saml"
)

func main() {
	if err := run(); err != nil {
		slog.Error("the test application ends", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	provider, err := provider(ctx)
	if err != nil {
		return err
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:"+provider.AcsURL.Port())
	if err != nil {
		return err
	}
	slog.Info("the test application is ready")
	a := &app{provider: provider, asked: map[string]bool{}}
	routes := http.NewServeMux()
	routes.HandleFunc("GET /{$}", a.ask)
	routes.HandleFunc("POST "+provider.AcsURL.Path, a.answer)
	server := &http.Server{Handler: routes, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second}
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// provider knows only what the page of the application in the portal shows.
func provider(ctx context.Context) (*saml.ServiceProvider, error) {
	answers, err := url.Parse(os.Getenv("APP_ANSWERS"))
	if err != nil {
		return nil, err
	}
	p := &saml.ServiceProvider{EntityID: os.Getenv("APP_ENTITY_ID"), AcsURL: *answers, AuthnNameIDFormat: saml.UnspecifiedNameIDFormat}
	if address := os.Getenv("APP_METADATA"); address != "" {
		p.IDPMetadata, err = metadata(ctx, address)
		return p, err
	}
	// The other way: each value by hand.
	block, _ := pem.Decode([]byte(os.Getenv("APP_CERTIFICATE")))
	if block == nil {
		return nil, errors.New("APP_CERTIFICATE is no certificate")
	}
	content := strings.Split(strings.TrimSpace(os.Getenv("APP_CERTIFICATE")), "\n")
	p.IDPMetadata = &saml.EntityDescriptor{EntityID: os.Getenv("APP_ISSUER"), IDPSSODescriptors: []saml.IDPSSODescriptor{{
		SSODescriptor: saml.SSODescriptor{RoleDescriptor: saml.RoleDescriptor{KeyDescriptors: []saml.KeyDescriptor{{
			Use: "signing", KeyInfo: saml.KeyInfo{X509Data: saml.X509Data{X509Certificates: []saml.X509Certificate{{
				Data: strings.Join(content[1:len(content)-1], ""),
			}}}},
		}}}},
		SingleSignOnServices: []saml.Endpoint{{Binding: saml.HTTPRedirectBinding, Location: os.Getenv("APP_SIGN_IN")}},
	}}}
	return p, nil
}

func metadata(ctx context.Context, address string) (*saml.EntityDescriptor, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil) //nolint:gosec // The address comes from the test.
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request) //nolint:gosec // The address comes from the test.
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	var found saml.EntityDescriptor
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the metadata address answers with %s", response.Status)
	}
	return &found, xml.NewDecoder(response.Body).Decode(&found)
}

type app struct {
	provider *saml.ServiceProvider
	mu       sync.Mutex
	// asked holds the IDs of the questions without an answer.
	asked map[string]bool
}

func (a *app) ask(w http.ResponseWriter, r *http.Request) {
	question, err := a.provider.MakeAuthenticationRequest(a.provider.GetSSOBindingLocation(saml.HTTPRedirectBinding), saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	address, err := question.Redirect("", a.provider)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.mu.Lock()
	a.asked[question.ID] = true
	a.mu.Unlock()
	http.Redirect(w, r, address.String(), http.StatusFound)
}

func (a *app) answer(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	var asked []string
	for id := range a.asked {
		asked = append(asked, id)
	}
	a.mu.Unlock()
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	assertion, err := a.provider.ParseResponse(r, asked)
	if err != nil {
		if wrong, ok := errors.AsType[*saml.InvalidResponseError](err); ok {
			err = wrong.PrivateErr
		}
		slog.Error("the answer is wrong", "error", err)
		page(w, http.StatusBadRequest, "The answer is wrong", nil)
		return
	}
	var roles []string
	for _, statement := range assertion.AttributeStatements {
		for _, attribute := range statement.Attributes {
			if attribute.Name != "roles" {
				continue
			}
			for _, value := range attribute.Values {
				roles = append(roles, value.Value)
			}
		}
	}
	if len(roles) == 0 {
		page(w, http.StatusForbidden, "You have no access", nil)
		return
	}
	page(w, http.StatusOK, "Your roles here, "+assertion.Subject.NameID.Value, roles)
}

func page(w http.ResponseWriter, status int, title string, roles []string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><link rel="icon" href="data:,"><h1>%s</h1><ul>`, html.EscapeString(title))
	for _, role := range roles {
		_, _ = fmt.Fprintf(w, "<li>%s", html.EscapeString(role))
	}
	_, _ = fmt.Fprint(w, `</ul><a href="/">Again</a>`)
}
