-- name: RequestableRoles :many
-- In the order in which an administrator made them. The application of a role comes with each of them.
select r.id, r.name, r.description, r.max_days, a.id as application_id, a.name as application_name,
  a.description as application_description, a.url as application_url, a.key as application_key,
  coalesce((
    select q.id::text from access_request q where q.role_id = r.id and q.subject_id = @person_id and q.status = 'pending'
  ), '')::text as pending_id
from role r join application a on a.id = r.application_id
where r.requestable and a.status = 'active'
order by a.key, r.id;

-- name: RoleToRequest :one
-- Everything that the rules need to know about a new request. Somebody who is deactivated at the same moment gets none:
-- the lock waits for that, and then there is no row.
select (r.requestable and a.status = 'active')::boolean as requestable, r.max_days, s.approver_kind, a.id as application_id,
  m.id as manager_id, coalesce(m.status = 'active', false)::boolean as manager_active,
  o.id as owner_id, coalesce(o.status = 'active', false)::boolean as owner_active,
  c.id as chosen_id, coalesce(c.status = 'active', false)::boolean as chosen_active,
  exists (
    select from portal_role t join person x on x.id = t.person_id
    where t.role = 'administrator' and t.ended_at is null and x.status = 'active' and x.id not in (@subject_id, @requester_id)
  )::boolean as other_administrator
from role r
  join application a on a.id = r.application_id
  join approval_step s on s.role_id = r.id and s.position = 1
  join person p on p.id = @subject_id and p.status = 'active'
  left join person m on m.id = p.manager_id
  left join person o on o.id = a.owner_id
  left join person c on c.id = s.approver_id
where r.id = @role_id
for share of p;

-- name: AddAccessRequest :one
insert into access_request (requester_id, subject_id, role_id, reason, valid_until, created_at)
values (@requester_id, @subject_id, @role_id, @reason, @valid_until, @now)
returning id;

-- name: AccessRequestsOf :many
-- Newest first, one more than a page. Or only one of them.
select q.id, q.reason, q.valid_until, q.status, q.created_at, q.closed_at, q.requester_id, q.subject_id,
  r.id as role_id, r.name as role_name, a.id as application_id, a.name as application_name, s.approver_kind,
  m.id as manager_id, m.display_name as manager_name, m.username as manager_username, coalesce(m.status = 'active', false)::boolean as manager_active,
  o.id as owner_id, o.display_name as owner_name, o.username as owner_username, coalesce(o.status = 'active', false)::boolean as owner_active,
  c.id as chosen_id, c.display_name as chosen_name, c.username as chosen_username, coalesce(c.status = 'active', false)::boolean as chosen_active
from access_request q
  join person p on p.id = q.subject_id
  join role r on r.id = q.role_id
  join application a on a.id = r.application_id
  join approval_step s on s.role_id = r.id and s.position = 1
  left join person m on m.id = p.manager_id
  left join person o on o.id = a.owner_id
  left join person c on c.id = s.approver_id
where @person_id in (q.requester_id, q.subject_id) and (sqlc.narg(only_id)::uuid is null or q.id = sqlc.narg(only_id)::uuid)
  and (sqlc.narg(before_id)::uuid is null or q.id < sqlc.narg(before_id)::uuid)
order by q.id desc
limit @most;

-- name: LockAccessRequest :one
select requester_id, subject_id, role_id, valid_until, status from access_request where id = @id for update;

-- name: CloseAccessRequest :exec
update access_request set status = @status, closed_at = @now::timestamptz where id = @id;

-- name: CancelRequestsAbout :many
update access_request set status = 'cancelled', closed_at = @now::timestamptz
where status = 'pending' and @person_id in (subject_id, requester_id)
returning id, subject_id, role_id;
