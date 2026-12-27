// Package storetest gives tests a real PostgreSQL, set up like an installation.
package storetest

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/aafeher/gopura/internal/config"
)

//go:embed Dockerfile
var dockerfile string

const (
	adminPassword    = "admin-test"
	ownerPassword    = "owner-test"
	appPassword      = "app-test"
	keycloakPassword = "keycloak-test"
)

// Database is an empty database for one test.
type Database struct {
	// Admin has all rights on the server.
	Admin config.Database
	// Owner runs migrations.
	Owner config.Database
	// App runs the portal.
	App config.Database
}

var (
	// One server for all tests of a package. The test library removes it when the process ends.
	server  = sync.OnceValues(startServer)
	counter atomic.Int64
)

// New creates a database with the rights that deploy/postgres/init.sh gives.
func New(t *testing.T) Database {
	t.Helper()
	address, err := server()
	if err != nil {
		t.Fatalf("start PostgreSQL, is Docker running? %v", err)
	}
	name := fmt.Sprintf("test_%d", counter.Add(1))
	admin := Connect(t, database(address, "postgres", adminPassword, "postgres"))
	for _, statement := range []string{
		"create database " + name + " owner gopura",
		"revoke all on database " + name + " from public",
		"grant connect on database " + name + " to gopura_app",
	} {
		if _, err := admin.Exec(t.Context(), statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	return Database{
		Admin: database(address, "postgres", adminPassword, name),
		Owner: database(address, "gopura", ownerPassword, name),
		App:   database(address, "gopura_app", appPassword, name),
	}
}

// Installed returns the database that deploy/postgres/init.sh created. All tests of a package share it.
func Installed(t *testing.T) Database {
	t.Helper()
	address, err := server()
	if err != nil {
		t.Fatalf("start PostgreSQL, is Docker running? %v", err)
	}
	return Database{
		Admin: database(address, "postgres", adminPassword, "gopura"),
		Owner: database(address, "gopura", ownerPassword, "gopura"),
		App:   database(address, "gopura_app", appPassword, "gopura"),
	}
}

// SignInEngine returns the database that deploy/postgres/init.sh created for the sign-in engine.
func SignInEngine(t *testing.T) config.Database {
	t.Helper()
	address, err := server()
	if err != nil {
		t.Fatalf("start PostgreSQL, is Docker running? %v", err)
	}
	return database(address, "keycloak", keycloakPassword, "keycloak")
}

// Connect opens a connection that is closed after the test.
func Connect(t *testing.T, db config.Database) *pgx.Conn {
	t.Helper()
	cfg, err := pgx.ParseConfig(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Password = db.Password.Reveal()
	conn, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.WithoutCancel(t.Context())) })
	return conn
}

// Disconnect makes the database unreachable, as if the server had stopped. The result makes it reachable again.
func (db Database) Disconnect(t *testing.T) (reconnect func()) {
	t.Helper()
	address, err := url.Parse(db.Admin.URL)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.Trim(address.Path, "/")
	address.Path = "/postgres"
	admin := Connect(t, config.Database{URL: address.String(), Password: db.Admin.Password})
	execute := func(statement string) {
		t.Helper()
		if _, err := admin.Exec(t.Context(), statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	execute("alter database " + name + " allow_connections false")
	execute("select pg_terminate_backend(pid, 5000) from pg_stat_activity where datname = '" + name + "'")
	return func() { execute("alter database " + name + " allow_connections true") }
}

func database(address, user, password, name string) config.Database {
	return config.Database{
		URL:      "postgres://" + user + "@" + address + "/" + name + "?sslmode=disable",
		Password: config.NewSecret(password),
	}
}

func startServer() (string, error) {
	_, image, found := strings.Cut(dockerfile, "\nFROM ")
	if !found {
		return "", errors.New("no image in the Dockerfile")
	}
	script, err := openInitScript()
	if err != nil {
		return "", err
	}
	defer func() { _ = script.Close() }()

	ctx := context.Background()
	container, err := testcontainers.Run(ctx, strings.TrimSpace(image),
		testcontainers.WithEnv(map[string]string{ //nolint:gosec // Passwords of a throwaway database, and paths of files.
			"POSTGRES_PASSWORD":          adminPassword,
			"GOPURA_OWNER_PASSWORD_FILE": "/run/owner",
			"GOPURA_APP_PASSWORD_FILE":   "/run/app",
			"KEYCLOAK_PASSWORD_FILE":     "/run/keycloak",
		}),
		testcontainers.WithFiles(
			testcontainers.ContainerFile{Reader: script, ContainerFilePath: "/docker-entrypoint-initdb.d/init.sh", FileMode: 0o755},
			testcontainers.ContainerFile{Reader: strings.NewReader(ownerPassword + "\n"), ContainerFilePath: "/run/owner", FileMode: 0o444},
			testcontainers.ContainerFile{Reader: strings.NewReader(appPassword + "\n"), ContainerFilePath: "/run/app", FileMode: 0o444},
			testcontainers.ContainerFile{Reader: strings.NewReader(keycloakPassword + "\n"), ContainerFilePath: "/run/keycloak", FileMode: 0o444},
		),
		testcontainers.WithCmdArgs("-c", "fsync=off"),
		testcontainers.WithExposedPorts("5432/tcp"),
		// The image starts the server twice: first for the init script, without a network address.
		testcontainers.WithWaitStrategy(wait.ForAll(
			wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
			wait.ForListeningPort("5432/tcp"),
		)),
	)
	if err != nil {
		return "", fmt.Errorf("run the container: %w", err)
	}
	// Once more, because the script must be repeatable.
	code, output, err := container.Exec(ctx, []string{"/docker-entrypoint-initdb.d/init.sh"})
	if err != nil {
		return "", fmt.Errorf("repeat the init script: %w", err)
	}
	if code != 0 {
		message, _ := io.ReadAll(output)
		return "", fmt.Errorf("the repeated init script ended with %d: %s", code, message)
	}
	host, err := container.Host(ctx)
	if err != nil {
		return "", fmt.Errorf("find the host: %w", err)
	}
	port, err := container.MappedPort(ctx, "5432/tcp")
	if err != nil {
		return "", fmt.Errorf("find the port: %w", err)
	}
	return net.JoinHostPort(host, port.Port()), nil
}

func openInitScript() (*os.File, error) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		return nil, errors.New("the path of the sources is unknown")
	}
	return os.Open(filepath.Join(filepath.Dir(here), "..", "..", "..", "deploy", "postgres", "init.sh"))
}
