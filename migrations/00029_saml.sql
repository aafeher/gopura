-- +goose Up

-- An application that uses SAML introduces itself with a name of its own, often an address.
alter table application
  add column entity_id text check (entity_id ~ '^[!-~]+$' and length(entity_id) <= 255),
  add check ((entity_id is not null) = (connection = 'saml')),
  add check (connection <> 'saml' or cardinality(redirect_uris) > 0);

-- The name in the sign-in engine: the one of SAML, or the key.
create unique index application_client_name on application (coalesce(entity_id, key)) where connection <> 'manual';

grant update (entity_id) on application to gopura_app;
