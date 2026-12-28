-- +goose Up

-- What somebody may do in the portal, besides what everybody may. A role is never deleted, it ends.
create table portal_role (
  id uuid primary key default uuidv7(),
  person_id uuid not null references person,
  role text not null check (role in ('administrator', 'auditor')),
  ended_at timestamptz,
  created_at timestamptz not null default now()
);

create unique index portal_role_open on portal_role (person_id, role) where ended_at is null;

-- What happened. The sequence is the order, and the key.
create table audit_event (
  sequence bigint generated always as identity primary key,
  at timestamptz not null,
  -- Without a person it was the portal itself.
  actor_id uuid references person,
  action text not null check (action <> ''),
  object_type text not null check (object_type <> ''),
  object_id uuid not null,
  before jsonb,
  after jsonb,
  created_at timestamptz not null default now()
);

grant select, insert on portal_role to gopura_app;
-- Nothing else, ever: nobody changes the past.
grant select, insert on audit_event to gopura_app;
