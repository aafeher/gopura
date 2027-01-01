-- +goose Up

-- Two roles that nobody may have together. The smaller ID comes first, so that a pair exists only once.
create table role_exclusion (
  id uuid primary key default uuidv7(),
  role_a_id uuid not null references role,
  role_b_id uuid not null references role,
  reason text not null check (reason <> ''),
  ended_at timestamptz,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  check (role_a_id < role_b_id)
);

create unique index role_exclusion_active on role_exclusion (role_a_id, role_b_id) where ended_at is null;
create index role_exclusion_b on role_exclusion (role_b_id) where ended_at is null;

grant select, insert, update (ended_at, updated_at) on role_exclusion to gopura_app;
