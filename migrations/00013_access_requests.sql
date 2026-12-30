-- +goose Up

-- Who asks for a role, for whom and until when.
create table access_request (
  id uuid primary key default uuidv7(),
  requester_id uuid not null references person,
  subject_id uuid not null references person,
  role_id uuid not null references role,
  -- As the person wrote it. It never gets into the log.
  reason text not null check (reason <> '' and length(reason) <= 1000),
  -- The last day, in the time zone of the organization.
  valid_until date not null,
  status text not null default 'pending' check (status in ('pending', 'approved', 'rejected', 'cancelled')),
  closed_at timestamptz,
  created_at timestamptz not null default now(),
  check ((status = 'pending') = (closed_at is null))
);

-- One at a time. It also is the list of what waits for a decision.
create unique index access_request_pending on access_request (subject_id, role_id) where status = 'pending';
create index access_request_requester on access_request (requester_id, id);
create index access_request_subject on access_request (subject_id, id);

-- +goose StatementBegin
create function refuse_closed_request() returns trigger
language plpgsql as $$
begin
  raise exception 'a request that is closed does not change' using errcode = 'insufficient_privilege';
end
$$;
-- +goose StatementEnd

create trigger access_request_closes_once before update on access_request
for each row when (old.status <> 'pending')
execute function refuse_closed_request();

grant select, insert, update (status, closed_at) on access_request to gopura_app;
