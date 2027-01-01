-- name: DriftAccounts :many
-- The accounts that should have a role.
select distinct p.keycloak_user_id from assignment g join person p on p.id = g.person_id where g.ended_at is null;

-- name: DriftApplications :many
-- Nobody signs in to a retired one, and one that is not set up has a job that waits.
select id from application where status = 'active' and keycloak_client_id is not null order by id;

-- name: Differences :many
-- What is held against what is approved. What has changed since the check began, or is still being passed on, is left out.
with held as (
  select unnest(@account_ids::text[]) as account_id, unnest(@account_names::text[]) as account_name,
    unnest(@application_ids::uuid[]) as application_id, unnest(@role_keys::text[]) as role_key
), approved as (
  select p.id as person_id, p.keycloak_user_id as account_id, p.username as account_name, r.application_id, r.id as role_id, r.key as role_key
  from assignment g join person p on p.id = g.person_id join role r on r.id = g.role_id
  where g.ended_at is null and r.application_id = any(@checked::uuid[])
), found as (
  select 'extra'::text as kind, p.id as person_id, r.id as role_id, h.account_id, h.account_name, h.application_id, h.role_key
  from held h
    left join person p on p.keycloak_user_id = h.account_id
    left join role r on r.application_id = h.application_id and r.key = h.role_key
  where not exists (
    select from approved a where a.account_id = h.account_id and a.application_id = h.application_id and a.role_key = h.role_key
  )
  union all
  select 'missing'::text, a.person_id, a.role_id, a.account_id, a.account_name, a.application_id, a.role_key
  from approved a
  where not exists (
    select from held h where h.account_id = a.account_id and h.application_id = a.application_id and h.role_key = a.role_key
  )
)
select f.kind::text as kind, f.person_id, f.role_id, f.account_id::text as account_id,
  f.account_name::text as account_name, f.application_id::uuid as application_id, f.role_key::text as role_key
from found f
where not exists (
  select from assignment g
  where g.person_id = f.person_id and g.role_id = f.role_id and (
    g.valid_from >= @started::timestamptz or g.ended_at >= @started::timestamptz
    or exists (select from work_item w where w.assignment_id = g.id and (w.status = 'open' or w.done_at >= @started::timestamptz))
  )
)
-- Somebody has had it corrected after the account was read.
and not exists (
  select from drift d where d.account_id = f.account_id and d.application_id = f.application_id and d.role_key = f.role_key
    and d.kind = f.kind and d.resolved_at >= @started::timestamptz
)
order by f.application_id, f.account_id, f.role_key;

-- name: LockDriftChecks :exec
-- Two copies of the portal do not compare at the same time. The number only has to be the same for all of them.
select pg_advisory_xact_lock(5);

-- name: OpenDrift :many
select d.id, d.kind, d.detected_at, d.account_id, d.account_name, d.role_key, d.role_id, r.name as role_name,
  a.id as application_id, a.name as application_name,
  p.id as person_id, p.display_name as person_name, p.username as person_username
from drift d
  join application a on a.id = d.application_id
  left join role r on r.id = d.role_id
  left join person p on p.id = d.person_id
where d.resolved_at is null
order by d.detected_at, d.id;

-- name: AddDrift :one
insert into drift (person_id, role_id, account_id, account_name, application_id, role_key, kind, detected_at)
values (sqlc.narg(person_id), sqlc.narg(role_id), @account_id, @account_name, @application_id, @role_key, @kind, @now::timestamptz)
returning id;

-- name: ResolveDrift :one
-- The actor is null if a later check has not found it any more.
update drift set resolved_at = @now::timestamptz, resolved_by_id = sqlc.narg(actor_id), resolution = @resolution::text
where id = @id and resolved_at is null
returning person_id, role_id, application_id, role_key, kind;

-- name: AddDriftCheck :one
insert into drift_check (started_at, finished_at, accounts) values (@started_at, @now::timestamptz, @accounts) returning id;

-- name: DriftToTake :one
-- Whether the portal knows the person. Another job then looks after the group of this role.
select d.account_id, d.application_id, d.role_key, coalesce(d.role_id::text, '')::text as role_id, (d.person_id is not null)::boolean as known
from drift d where d.id = @id;

-- name: CountDrift :one
select count(*) from drift where resolved_at is null;

-- name: LastDriftCheck :one
select finished_at from drift_check order by finished_at desc limit 1;
