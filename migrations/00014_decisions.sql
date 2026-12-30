-- +goose Up

-- What somebody decided about a request.
create table decision (
  id uuid primary key default uuidv7(),
  request_id uuid not null references access_request,
  position int not null default 1 check (position > 0),
  approver_id uuid not null references person,
  result text not null check (result in ('approve', 'reject')),
  -- For whoever asked. Like the reason, it never gets into the log.
  comment text not null default '' check (length(comment) <= 1000),
  decided_at timestamptz not null,
  created_at timestamptz not null default now(),
  unique (request_id, position),
  check (result = 'approve' or comment <> '')
);

-- So that an assignment can only say what its request says.
alter table access_request add unique (id, subject_id, role_id);

-- Who has which role, from when until when. It ends, but it is never deleted.
create table assignment (
  id uuid primary key default uuidv7(),
  person_id uuid not null references person,
  role_id uuid not null references role,
  request_id uuid not null unique,
  valid_from timestamptz not null,
  -- The last day, in the time zone of the organization.
  valid_until date not null,
  ended_at timestamptz,
  end_reason text check (end_reason in ('expired', 'revoked', 'review', 'left')),
  created_at timestamptz not null default now(),
  foreign key (request_id, person_id, role_id) references access_request (id, subject_id, role_id),
  check ((ended_at is null) = (end_reason is null))
);

create unique index assignment_active on assignment (person_id, role_id) where ended_at is null;

-- What has to happen so that an assignment is true in the application too.
create table work_item (
  id uuid primary key default uuidv7(),
  assignment_id uuid not null references assignment,
  kind text not null check (kind in ('keycloak_add', 'keycloak_remove')),
  status text not null default 'open' check (status in ('open', 'done')),
  done_at timestamptz,
  created_at timestamptz not null,
  unique (assignment_id, kind),
  check ((status = 'done') = (done_at is not null))
);

grant select, insert on decision to gopura_app;
grant select, insert on assignment to gopura_app;
grant select, insert, update (status, done_at) on work_item to gopura_app;
