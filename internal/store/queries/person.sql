-- name: HadAdministrator :one
-- Also one whose role has ended.
select exists (select from portal_role where role = 'administrator')::boolean;

-- name: LockFirstAdministrator :exec
-- Until the end of the transaction. The number only has to be the same for everybody who makes a first administrator.
select pg_advisory_xact_lock(4);

-- name: AddPortalRole :exec
insert into portal_role (person_id, role, created_at) values (@person_id, @role, @now);

-- name: AddAuditEvent :exec
insert into audit_event (at, actor_id, action, object_type, object_id, before, after)
values (@at, sqlc.narg(actor_id), @action, @object_type, @object_id, sqlc.narg(before), sqlc.narg(after));
