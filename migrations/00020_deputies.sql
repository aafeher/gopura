-- +goose Up

-- Who decides in the place of somebody who is away, and from when until when. The days are those of the organization.
create table deputy (
  id uuid primary key default uuidv7(),
  person_id uuid not null references person,
  deputy_id uuid not null references person,
  valid_from date not null,
  valid_until date not null,
  -- Somebody has ended it, or has chosen another one. Without that it ends with its last day.
  ended_at timestamptz,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  check (deputy_id <> person_id),
  check (valid_until >= valid_from)
);

create unique index deputy_of_person on deputy (person_id) where ended_at is null;

grant select, insert, update (ended_at, updated_at) on deputy to gopura_app;
