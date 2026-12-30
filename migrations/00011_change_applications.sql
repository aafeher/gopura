-- +goose Up

-- The version of the application that the sign-in engine has. As long as it is another one, a change is on its way.
alter table application add column keycloak_version timestamptz;

-- Not the keys: the application refers to them.
grant update (name, description, url, owner_id, redirect_uris, pkce, signature_algorithm, status, updated_at, keycloak_version)
  on application to gopura_app;
grant update (name, description, updated_at) on role to gopura_app;
