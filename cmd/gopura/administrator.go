package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

type administrators interface {
	HadAdministrator(context.Context) (bool, error)
	AddFirstAdministrator(context.Context, store.Person, time.Time) (bool, error)
}

type accounts interface {
	AddPerson(context.Context, keycloak.NewPerson) (string, bool, error)
}

// ensureAdministrator makes the first administrator, unless there ever was one. It can be repeated: if it stops halfway, the
// next call finds the account and goes on.
func ensureAdministrator(ctx context.Context, wanted config.Administrator, db administrators, engine accounts, logger *slog.Logger) error {
	had, err := db.HadAdministrator(ctx)
	if err != nil || had {
		return err
	}
	if wanted.Username == "" {
		logger.Warn("there is no administrator, and the settings name none. See \"The first administrator\" in docs/operations.md.")
		return nil
	}
	id, added, err := engine.AddPerson(ctx, keycloak.NewPerson{
		Username: wanted.Username, Email: wanted.Email, GivenName: wanted.GivenName, FamilyName: wanted.FamilyName,
		StartPassword: wanted.Password,
	})
	if err != nil {
		return err
	}
	person := store.Person{
		KeycloakUserID: id, Username: wanted.Username, Email: wanted.Email, DisplayName: wanted.GivenName + " " + wanted.FamilyName,
	}
	if made, err := db.AddFirstAdministrator(ctx, person, time.Now()); err != nil || !made {
		return err
	}
	if added {
		logger.Info("made the first administrator")
	} else {
		logger.Info("the first administrator had an account already, its password stays")
	}
	return nil
}
