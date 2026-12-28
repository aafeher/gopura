-- +goose Up

-- Everybody who has signed in. The sign-in engine is the source of these names, the portal keeps a copy.
create table person (
  id uuid primary key default uuidv7(),
  -- The ID in the sign-in engine. It never changes, the other columns can.
  keycloak_user_id text not null unique check (keycloak_user_id <> ''),
  username text not null check (username <> ''),
  email text check (email <> ''),
  display_name text not null check (display_name <> ''),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table session (
  -- SHA-256 of the ID in the cookie. The ID itself is nowhere, so a copy of the database opens no session.
  token_hash bytea primary key check (length(token_hash) = 32),
  person_id uuid not null references person,
  -- The session in the sign-in engine, to end both together.
  keycloak_session_id text not null check (keycloak_session_id <> ''),
  tokens_encrypted bytea,
  -- When the person proved who they are. That can be before the session began.
  signed_in_at timestamptz not null,
  last_seen_at timestamptz not null,
  expires_at timestamptz not null,
  ended_at timestamptz,
  created_at timestamptz not null default now(),
  check (expires_at > signed_in_at),
  -- An ended session keeps no tokens.
  check ((ended_at is null) = (tokens_encrypted is not null))
);

create index session_person_id on session (person_id);
create index session_keycloak_session_id on session (keycloak_session_id);

-- Nobody is deleted, and a session never changes its person or its lifetime.
grant select, insert on person to gopura_app;
grant update (username, email, display_name, updated_at) on person to gopura_app;
grant select, insert on session to gopura_app;
grant update (tokens_encrypted, last_seen_at, ended_at) on session to gopura_app;
