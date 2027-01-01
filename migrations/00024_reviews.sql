-- +goose Up

-- How often the access to an application is reviewed, and when the next review begins. Without the first there is none.
alter table application
  add column review_months int check (review_months in (3, 6, 12)),
  add column next_review_on date,
  add constraint application_next_review check ((review_months is null) = (next_review_on is null));

grant update (review_months, next_review_on) on application to gopura_app;

-- A review asks about every access that there is when it begins. What nobody has confirmed after the last day ends.
create table review (
  id uuid primary key default uuidv7(),
  application_id uuid not null references application,
  starts_on date not null,
  due_on date not null check (due_on >= starts_on),
  reminded_at timestamptz,
  warned_at timestamptz,
  closed_at timestamptz,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create unique index review_open on review (application_id) where closed_at is null;
create index review_application on review (application_id);

create table review_item (
  review_id uuid not null references review,
  assignment_id uuid not null references assignment,
  result text check (result in ('keep', 'remove')),
  -- Empty after "remove" if nobody has decided in time.
  reviewer_id uuid references person,
  decided_at timestamptz,
  created_at timestamptz not null default now(),
  primary key (review_id, assignment_id),
  check ((result is null) = (decided_at is null)),
  check (case when result = 'keep' then reviewer_id is not null when result is null then reviewer_id is null else true end)
);

create index review_item_assignment on review_item (assignment_id);

grant select, insert, update (due_on, reminded_at, warned_at, closed_at, updated_at) on review to gopura_app;
grant select, insert, update (result, reviewer_id, decided_at) on review_item to gopura_app;
