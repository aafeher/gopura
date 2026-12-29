-- +goose Up

-- What people can sign in to through the portal.
create table application (
  id uuid primary key default uuidv7(),
  -- The application refers to it, so it never changes.
  key text not null unique check (key ~ '^[a-z0-9]+(-[a-z0-9]+)*$' and length(key) between 2 and 50),
  -- By language.
  name jsonb not null check (jsonb_typeof(name) = 'object' and name <> '{}'),
  description jsonb not null default '{}' check (jsonb_typeof(description) = 'object'),
  -- Where people open it.
  url text not null check (url <> ''),
  owner_id uuid references person,
  connection text not null check (connection in ('oidc', 'saml', 'manual')),
  -- Where the sign-in engine may send people back, each exactly.
  redirect_uris text[] not null default '{}' check (array_position(redirect_uris, null) is null),
  -- Off only for an application that is too old for it.
  pkce boolean not null default true,
  signature_algorithm text not null default 'ES256' check (signature_algorithm in ('ES256', 'RS256')),
  -- Missing until the sign-in engine knows the application.
  keycloak_client_id text unique check (keycloak_client_id <> ''),
  status text not null default 'active' check (status in ('active', 'retired')),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  check (connection <> 'oidc' or cardinality(redirect_uris) > 0)
);

create index application_owner on application (owner_id);

-- What somebody can be in an application.
create table role (
  id uuid primary key default uuidv7(),
  application_id uuid not null references application,
  -- The application finds it in the token, so it never changes.
  key text not null check (key ~ '^[A-Za-z0-9]+([._-][A-Za-z0-9]+)*$' and length(key) <= 50),
  name jsonb not null check (jsonb_typeof(name) = 'object' and name <> '{}'),
  description jsonb not null default '{}' check (jsonb_typeof(description) = 'object'),
  -- Missing until the sign-in engine has the group.
  keycloak_group_id text unique check (keycloak_group_id <> ''),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

-- "admin" and "Admin" in one application would only confuse people.
create unique index role_key on role (application_id, lower(key));

grant select, insert, update (keycloak_client_id) on application to gopura_app;
grant select, insert, update (keycloak_group_id) on role to gopura_app;
