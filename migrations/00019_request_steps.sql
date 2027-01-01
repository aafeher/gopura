-- +goose Up

-- The steps of a request are those that its role had when somebody asked. A later change of the role counts for new requests
-- only. Otherwise somebody could take out a step that an open request still waits for. Who decides in a step is still worked
-- out anew each time.
create table request_step (
  id uuid primary key default uuidv7(),
  request_id uuid not null references access_request,
  position integer not null check (position > 0),
  approver_kind text not null check (approver_kind in ('manager', 'application_owner', 'person')),
  approver_id uuid references person,
  created_at timestamptz not null default now(),
  unique (request_id, position),
  check ((approver_kind = 'person') = (approver_id is not null))
);

-- Until now every role had one step.
insert into request_step (request_id, position, approver_kind, approver_id)
select q.id, s.position, s.approver_kind, s.approver_id from access_request q join approval_step s on s.role_id = q.role_id;

-- Nobody decides about a step that the request does not have.
alter table decision add foreign key (request_id, position) references request_step (request_id, position);

grant select, insert on request_step to gopura_app;
-- The steps of a role are a setting. The log keeps what they were.
grant delete on approval_step to gopura_app;
revoke update (approver_kind, approver_id, updated_at) on approval_step from gopura_app;
