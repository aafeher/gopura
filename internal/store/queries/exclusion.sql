-- name: AddExclusion :one
-- There is no row if the first role does not belong to the application, the other one does not exist, or both are the same.
insert into role_exclusion (role_a_id, role_b_id, reason, created_at, updated_at)
select least(r.id, o.id), greatest(r.id, o.id), @reason, @now::timestamptz, @now::timestamptz
from role r, role o
where r.id = @role_id and r.application_id = @application_id and o.id = @other_role_id and o.id <> r.id
returning id;

-- name: EndExclusion :one
-- The role is the one of the application. If both are, it is the first.
update role_exclusion x set ended_at = @now::timestamptz, updated_at = @now::timestamptz
from role r
where x.id = @id and x.ended_at is null and r.application_id = @application_id and r.id in (x.role_a_id, x.role_b_id)
  and (r.id = x.role_a_id or not exists (select from role a where a.id = x.role_a_id and a.application_id = r.application_id))
returning r.id as role_id, (case r.id when x.role_a_id then x.role_b_id else x.role_a_id end)::uuid as other_role_id;

-- name: ExclusionsOfApplication :many
-- Seen from the roles of the application. If both roles are its own, the pair comes once.
select x.id, x.reason, r.id as role_id, r.name as role_name,
  o.id as other_id, o.name as other_name, a.id as other_application_id, a.name as other_application_name
from role_exclusion x
  join role r on r.id in (x.role_a_id, x.role_b_id) and r.application_id = @application_id
  join role o on o.id in (x.role_a_id, x.role_b_id) and o.id <> r.id
  join application a on a.id = o.application_id
where x.ended_at is null and (o.application_id <> r.application_id or r.id < o.id)
order by r.id, a.key, o.id;

-- name: HoldersOfBoth :many
-- Who has both roles of a pair now, for example since before the exclusion.
select x.id as exclusion_id, p.id, p.display_name, p.username
from role_exclusion x
  join assignment g on g.role_id = x.role_a_id and g.ended_at is null
  join assignment h on h.role_id = x.role_b_id and h.ended_at is null and h.person_id = g.person_id
  join person p on p.id = g.person_id
where x.id = any(@exclusion_ids::uuid[])
order by p.display_name, p.id;

-- name: RolesExcludedFor :many
-- The roles that these people may not get, each with the role because of which.
select g.person_id, (case x.role_a_id when g.role_id then x.role_b_id else x.role_a_id end)::uuid as excluded_id, x.reason,
  r.id as role_id, r.name as role_name, a.id as application_id, a.name as application_name
from assignment g
  join role_exclusion x on x.ended_at is null and g.role_id in (x.role_a_id, x.role_b_id)
  join role r on r.id = g.role_id
  join application a on a.id = r.application_id
where g.person_id = any(@person_ids::uuid[]) and g.ended_at is null
order by a.key, r.id;

-- name: RoleKeys :many
select r.id, r.key, a.key as application_key from role r join application a on a.id = r.application_id where r.id = any(@ids::uuid[]);

-- name: LockSubject :exec
-- Two approvals for the same person wait for each other. Otherwise each could give one of two roles that exclude each other.
-- This comes before the lock of the request, in the same order as when somebody is deactivated. While an administrator edits
-- the person, a decision waits until the sign-in engine has answered.
select from person where id = (select q.subject_id from access_request q where q.id = @request_id) for no key update;
