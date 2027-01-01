-- +goose Up

-- When the portal has compared what it has approved with what the sign-in engine really gives. Only checks that came to an end.
create table drift_check (
  id uuid primary key default uuidv7(),
  started_at timestamptz not null,
  finished_at timestamptz not null check (finished_at >= started_at),
  accounts int not null check (accounts >= 0),
  created_at timestamptz not null default now()
);

create index drift_check_finished on drift_check (finished_at);

-- A difference between the two.
create table drift (
  id uuid primary key default uuidv7(),
  -- Somebody can have made the account or the role in the sign-in engine only. Then the portal knows no person or no role.
  person_id uuid references person,
  role_id uuid references role,
  account_id text not null check (account_id <> ''),
  account_name text not null,
  application_id uuid not null references application,
  role_key text not null check (role_key <> ''),
  kind text not null check (kind in ('extra', 'missing')),
  detected_at timestamptz not null,
  resolved_at timestamptz,
  resolved_by_id uuid references person,
  -- Somebody has had it corrected, or a later check has not found it any more.
  resolution text check (resolution in ('corrected', 'gone')),
  created_at timestamptz not null default now(),
  check ((resolved_at is null) = (resolution is null)),
  check ((resolved_by_id is not null) = (resolution is not distinct from 'corrected')),
  check (kind = 'extra' or (person_id is not null and role_id is not null))
);

create unique index drift_open on drift (account_id, application_id, role_key, kind) where resolved_at is null;
create index drift_person on drift (person_id);
create index drift_role on drift (role_id);
create index drift_application on drift (application_id);

grant select, insert on drift_check to gopura_app;
grant select, insert, update (resolved_at, resolved_by_id, resolution) on drift to gopura_app;
