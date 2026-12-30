-- +goose Up

alter table role
  -- Whether people can ask for it themselves.
  add column requestable boolean not null default true,
  -- The longest time in days that somebody can ask for. Empty means no limit.
  add column max_days integer check (max_days between 1 and 3650);

-- Who decides about a request. Several steps come one after the other.
create table approval_step (
  id uuid primary key default uuidv7(),
  role_id uuid not null references role,
  position integer not null check (position > 0),
  approver_kind text not null check (approver_kind in ('manager', 'application_owner', 'person')),
  approver_id uuid references person,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  unique (role_id, position),
  check ((approver_kind = 'person') = (approver_id is not null))
);

create index approval_step_approver on approval_step (approver_id);

-- No role is without a step, so that nobody gets anything without a decision.
insert into approval_step (role_id, position, approver_kind) select id, 1, 'manager' from role;

grant select, insert, update (approver_kind, approver_id, updated_at) on approval_step to gopura_app;
grant update (requestable, max_days) on role to gopura_app;
