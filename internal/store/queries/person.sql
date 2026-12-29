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

-- name: People :many
-- One more than a page, to know whether there is a next one. Every word has to be somewhere in the names or the address.
select p.id, p.username, p.email, p.display_name, p.status, p.invited_at,
  exists (
    select from portal_role r where r.person_id = p.id and r.role = 'administrator' and r.ended_at is null
  )::boolean as administrator
from person p
where not exists (
    select from unnest(@words::text[]) word
    where position(search_text(word) in search_text(concat_ws(' ', p.display_name, p.username, p.email))) = 0
  )
  and (
    sqlc.narg(after_id)::uuid is null
    or (p.display_name collate "und-x-icu", p.id) > (@after_name::text collate "und-x-icu", sqlc.narg(after_id)::uuid)
  )
order by p.display_name collate "und-x-icu", p.id
limit @most;

-- name: PersonByID :one
select p.id, p.keycloak_user_id, p.username, p.email, p.display_name, p.given_name, p.family_name, p.status, p.invited_at,
  exists (
    select from portal_role r where r.person_id = p.id and r.role = 'administrator' and r.ended_at is null
  )::boolean as administrator
from person p where p.id = @id;

-- name: PersonIsKnown :one
-- The names that nobody has yet can still be taken in the sign-in engine.
select exists (select from person where username = @username)::boolean;

-- name: AddInvitedPerson :one
insert into person (keycloak_user_id, username, email, display_name, given_name, family_name, status, created_at, updated_at)
values (@keycloak_user_id, @username, @email, @display_name, @given_name, @family_name, 'invited', @now, @now)
returning id;

-- name: WithdrawInvitation :execrows
-- Only while nobody has signed in, and only if nobody else changed the account in the meantime.
update person set invited_at = null, updated_at = @now
where id = @id and keycloak_user_id = @keycloak_user_id and status = 'invited';

-- name: ChangeAccount :execrows
-- On the same conditions.
update person set keycloak_user_id = @next, updated_at = @now
where id = @id and keycloak_user_id = @previous and status = 'invited';

-- name: InvitationSent :exec
update person set invited_at = @now::timestamptz, updated_at = @now where id = @id and keycloak_user_id = @keycloak_user_id;
