// The program demo fills the development environment with people and applications. scripts/dev/example.sh runs it.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

// Demo people sign in with this password once. Then everybody chooses their own, as in an installation.
const passwordVariable = "DEMO_PASSWORD_FILE"

func main() {
	if err := run(); err != nil {
		slog.Error("the demo data is not complete", "error", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 4 {
		return errors.New("use: demo <address of the example application> <file for its client secret> <file that marks the end>")
	}
	var environ []string
	for _, variable := range os.Environ() {
		if strings.HasPrefix(variable, "GOPURA_") {
			environ = append(environ, variable)
		}
	}
	cfg, err := config.Load(environ)
	if err != nil {
		return err
	}
	password, err := os.ReadFile(os.Getenv(passwordVariable)) //nolint:gosec // The developer names the file.
	if err != nil {
		return fmt.Errorf("read the start password: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := store.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	engine, err := keycloak.New(cfg.Keycloak, cfg.URL, cfg.Mail, cfg.Language, slog.Default())
	if err != nil {
		return err
	}
	d := demo{db: db, engine: engine, password: config.NewSecret(strings.TrimSpace(string(password))), example: os.Args[1], marker: os.Args[3], pause: time.Second}
	secret, err := d.fill(ctx)
	if err != nil {
		return err
	}
	return os.WriteFile(os.Args[2], []byte(secret.Reveal()), 0o600) //nolint:gosec // The developer names the file.
}
