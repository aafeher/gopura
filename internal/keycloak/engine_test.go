package keycloak

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/aafeher/gopura/internal/config"
)

const (
	testAdmin         = "tests"
	testAdminPassword = "admin-test"
	testSetupSecret   = "setup-test"
)

// One engine for all tests of the package, because it starts slowly. The test library removes it at the end.
var engine = sync.OnceValues(startEngine)

// Where the engine says that a session has ended, and what it said.
var (
	notifyURL string
	messages  = make(chan string, 100)
	// The same for an application, and an address that never answers.
	applicationMessages = make(chan string, 100)
)

const (
	applicationEndedPath = "/application/ended"
	hangingPath          = "/hanging"
)

// listenForMessages serves the address of the portal that the engine calls, and returns its port.
func listenForMessages() (int, error) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+endedPath, func(_ http.ResponseWriter, r *http.Request) {
		messages <- r.PostFormValue("logout_token")
	})
	mux.HandleFunc("POST "+applicationEndedPath, func(_ http.ResponseWriter, r *http.Request) {
		applicationMessages <- r.PostFormValue("logout_token")
	})
	mux.HandleFunc("POST "+hangingPath, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	port := listener.Addr().(*net.TCPAddr).Port
	notifyURL = "http://" + net.JoinHostPort(testcontainers.HostInternal, strconv.Itoa(port))
	return port, nil
}

// The mail server of the tests, and what it received.
var (
	mailPort int
	mails    = make(chan string, 100)
)

// listenForMail accepts every message, and returns the port.
func listenForMail() (int, error) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go receive(textproto.NewConn(connection))
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func receive(c *textproto.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.PrintfLine("220 mail")
	for {
		line, err := c.ReadLine()
		if err != nil {
			return
		}
		switch verb, _, _ := strings.Cut(strings.ToUpper(line), " "); verb {
		case "DATA":
			_ = c.PrintfLine("354 go on")
			content, err := c.ReadDotBytes()
			if err != nil {
				return
			}
			mails <- string(content)
			_ = c.PrintfLine("250 ok")
		case "QUIT":
			_ = c.PrintfLine("221 bye")
			return
		default:
			_ = c.PrintfLine("250 ok")
		}
	}
}

func startEngine() (string, error) {
	port, err := listenForMessages()
	if err != nil {
		return "", err
	}
	if mailPort, err = listenForMail(); err != nil {
		return "", err
	}
	// Exactly the release that an installation runs.
	dockerfile, err := os.ReadFile("../../keycloak/Dockerfile")
	if err != nil {
		return "", err
	}
	_, rest, _ := strings.Cut(string(dockerfile), "\nFROM ")
	image, _, found := strings.Cut(rest, "\n")
	if !found {
		return "", errors.New("no image in the Dockerfile")
	}
	ctx := context.Background()
	container, err := testcontainers.Run(ctx, image,
		testcontainers.WithEnv(map[string]string{
			"KC_PROXY_HEADERS":            "xforwarded",
			"KC_BOOTSTRAP_ADMIN_USERNAME": testAdmin,
			"KC_BOOTSTRAP_ADMIN_PASSWORD": testAdminPassword,
			// Another name than the address that the portal uses, as in an installation.
			"KC_HOSTNAME":       "https://gopura.test",
			"KC_HTTP_ENABLED":   "true",
			"KC_HEALTH_ENABLED": "true",
			// The same as in compose.yaml.
			"KC_SPI_CONNECTIONS_HTTP_CLIENT__DEFAULT__ESTABLISH_CONNECTION_TIMEOUT_MILLIS": "2000",
			"KC_SPI_CONNECTIONS_HTTP_CLIENT__DEFAULT__SOCKET_TIMEOUT_MILLIS":               "2000",
		}),
		testcontainers.WithCmd("start-dev"),
		testcontainers.WithHostPortAccess(port, mailPort),
		testcontainers.WithExposedPorts("8080/tcp", "9000/tcp"),
		// Each of them would give up after a minute, too early for a busy computer.
		testcontainers.WithWaitStrategyAndDeadline(3*time.Minute,
			wait.ForHTTP("/health/ready").WithPort("9000/tcp").WithStartupTimeout(3*time.Minute),
			wait.ForListeningPort("8080/tcp").WithStartupTimeout(3*time.Minute)),
	)
	if err != nil {
		return "", fmt.Errorf("run the container: %w", err)
	}
	host, err := container.Host(ctx)
	if err != nil {
		return "", err
	}
	published, err := container.MappedPort(ctx, "8080/tcp")
	if err != nil {
		return "", err
	}
	return "http://" + net.JoinHostPort(host, published.Port()), nil
}

// administrator signs in with all rights, to prepare and to look, like somebody in the console of the engine.
func administrator(t *testing.T) *session {
	t.Helper()
	address, err := engine()
	if err != nil {
		t.Fatalf("start the sign-in engine, is Docker running? %v", err)
	}
	c := newClient(address)
	token, err := c.token(t.Context(), "master", url.Values{
		"grant_type": {"password"}, "client_id": {"admin-cli"},
		"username": {testAdmin}, "password": {testAdminPassword},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &session{client: c, token: token}
}

func do(t *testing.T, s *session, method, path string, in, out any) {
	t.Helper()
	if err := s.call(t.Context(), method, path, in, out); err != nil {
		t.Fatal(err)
	}
}

// fresh returns the settings for an engine as it is after its first start: with temporary access, without our realm.
func fresh(t *testing.T) config.Keycloak {
	t.Helper()
	a := administrator(t)
	if err := a.call(t.Context(), http.MethodDelete, "/admin/realms/gopura", nil, nil); err != nil && !isStatus(err, http.StatusNotFound) {
		t.Fatal(err)
	}
	allowSetup(t, a)
	return settings(t, strings.Repeat("a", 64))
}

func settings(t *testing.T, key string) config.Keycloak {
	t.Helper()
	address, err := engine()
	if err != nil {
		t.Fatal(err)
	}
	return config.Keycloak{URL: address, Key: config.NewSecret(key), SetupSecret: config.NewSecret(testSetupSecret)}
}

// allowSetup creates the temporary access, like "kc.sh bootstrap-admin service" does.
func allowSetup(t *testing.T, a *session) {
	t.Helper()
	removeSetup(t, a)
	do(t, a, http.MethodPost, "/admin/realms/master/clients", object{
		"clientId": setupClient, "secret": testSetupSecret, "serviceAccountsEnabled": true, "standardFlowEnabled": false,
	}, nil)
	id := clientID(t, a, "master", setupClient)
	var user, role object
	do(t, a, http.MethodGet, "/admin/realms/master/clients/"+id+"/service-account-user", nil, &user)
	do(t, a, http.MethodGet, "/admin/realms/master/roles/admin", nil, &role)
	do(t, a, http.MethodPost, "/admin/realms/master/users/"+user["id"].(string)+"/role-mappings/realm", []object{role}, nil)
	var scopes []object
	do(t, a, http.MethodGet, "/admin/realms/master/client-scopes", nil, &scopes)
	for _, scope := range scopes {
		if scope["name"] == adminScope {
			do(t, a, http.MethodPut, "/admin/realms/master/clients/"+id+"/default-client-scopes/"+scope["id"].(string), nil, nil)
		}
	}
}

func removeSetup(t *testing.T, a *session) {
	t.Helper()
	if id := clientID(t, a, "master", setupClient); id != "" {
		do(t, a, http.MethodDelete, "/admin/realms/master/clients/"+id, nil, nil)
	}
}

func clientID(t *testing.T, a *session, realm, name string) string {
	t.Helper()
	id, err := a.clientID(t.Context(), realm, name)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
