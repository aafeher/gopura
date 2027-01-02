-- name: HadAdministrator :one
-- Also one whose role has ended.
select exists (select from portal_role where role = 'administrator')::boolean;

-- name: LockAdministrators :exec
-- Until the end of the transaction. The number only has to be the same for everybody who changes who is an administrator.
select pg_advisory_xact_lock(4);

-- name: IsAdministrator :one
select exists (
  select from portal_role where person_id = @person_id and role = 'administrator' and ended_at is null
)::boolean;

-- name: SomeAdministratorStays :one
-- Somebody who is an administrator and has no leaving date.
select exists (
  select from portal_role r join person p on p.id = r.person_id
  where r.role = 'administrator' and r.ended_at is null and p.status = 'active' and p.ends_on is null
)::boolean;

-- name: EndPortalRole :execrows
update portal_role set ended_at = @now::timestamptz where person_id = @person_id and role = @role and ended_at is null;

-- name: EndPortalRoles :many
update portal_role set ended_at = @now::timestamptz where person_id = @person_id and ended_at is null returning role;

-- name: AddPortalRole :exec
insert into portal_role (person_id, role, created_at) values (@person_id, @role, @now);

-- name: AddAuditEvent :exec
insert into audit_event (at, actor_id, action, object_type, object_id, before, after)
values (@at, sqlc.narg(actor_id), @action, @object_type, @object_id, sqlc.narg(before), sqlc.narg(after));

-- name: People :many
-- One more than a page, to know whether there is a next one. Every word has to be somewhere in the names or the address.
select p.id, p.username, p.email, p.display_name, p.status, p.ends_on, p.invited_at,
  exists (
    select from portal_role r where r.person_id = p.id and r.role = 'administrator' and r.ended_at is null
  )::boolean as administrator,
  exists (
    select from portal_role r where r.person_id = p.id and r.role = 'auditor' and r.ended_at is null
  )::boolean as auditor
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
select p.id, p.keycloak_user_id, p.username, p.email, p.display_name, p.given_name, p.family_name, p.status, p.ends_on, p.invited_at,
  exists (
    select from portal_role r where r.person_id = p.id and r.role = 'administrator' and r.ended_at is null
  )::boolean as administrator,
  exists (
    select from portal_role r where r.person_id = p.id and r.role = 'auditor' and r.ended_at is null
  )::boolean as auditor,
  p.manager_id, m.display_name as manager_name, m.username as manager_username, p.updated_at
from person p left join person m on m.id = p.manager_id
where p.id = @id;

-- name: LockManagers :exec
-- Until the end of the transaction. Otherwise two changes at the same moment could make a circle together.
select pg_advisory_xact_lock(6);

-- name: LockPerson :one
-- The log may still refer to the person: otherwise two people who edit each other would wait for each other forever.
select keycloak_user_id, email, given_name, family_name, manager_id, status, ends_on, updated_at from person where id = @id for no key update;

-- name: ReportsTo :one
-- Whether a person reports to another one, directly or through others. Everybody reports to themselves.
with recursive above (person_id, above_id) as (
  select p.id, p.manager_id from person p where p.id = @id
  union
  select m.id, m.manager_id from above join person m on m.id = above_id
)
select (count(*) > 0)::boolean from above where person_id = @other::uuid;

-- name: EditPerson :exec
-- The time is the version for the next change, so it moves in any case.
update person
set given_name = @given_name, family_name = @family_name, display_name = @display_name, email = sqlc.narg(email),
  manager_id = sqlc.narg(manager_id), updated_at = greatest(@now, updated_at + interval '1 microsecond'),
  invited_at = case when @withdraw::boolean then null else invited_at end
where id = @id;

-- name: Deactivate :exec
-- The invitation and the leaving date no longer count, also if the person returns.
update person
set status = 'left', former_status = case status when 'invited' then 'invited' else 'active' end, invited_at = null, ends_on = null,
  updated_at = greatest(@now, updated_at + interval '1 microsecond')
where id = @id;

-- name: SetLastDay :exec
update person set ends_on = sqlc.narg(ends_on)::date, updated_at = greatest(@now, updated_at + interval '1 microsecond') where id = @id;

-- name: PeopleToDeactivate :many
-- Those whose last day is over. Whoever was deactivated before version 0.2.0 kept the access, which ends now too.
select p.id from person p
where p.ends_on < @today::date or p.status = 'left' and exists (select from assignment g where g.person_id = p.id and g.ended_at is null)
order by p.ends_on, p.id;

-- name: Reactivate :one
update person
set status = former_status, former_status = null, updated_at = greatest(@now, updated_at + interval '1 microsecond')
where id = @id
returning status;

-- name: PersonIsKnown :one
-- The names that nobody has yet can still be taken in the sign-in engine.
select exists (select from person where username = @username)::boolean;

-- name: AddInvitedPerson :one
insert into person (keycloak_user_id, username, email, display_name, given_name, family_name, status, created_at, updated_at)
values (@keycloak_user_id, @username, @email, @display_name, @given_name, @family_name, 'invited', @now, @now)
returning id;

-- name: WithdrawInvitation :execrows
-- Only while nobody has signed in, and only if nobody else changed the person or the account in the meantime.
update person set invited_at = null, updated_at = greatest(@now, updated_at + interval '1 microsecond')
where id = @id and keycloak_user_id = @keycloak_user_id and updated_at = @version and status = 'invited';

-- name: ChangeAccount :one
-- Only while nobody has signed in, and only if the address and the account are still the same. Whoever was deactivated in
-- the meantime has the new account too, otherwise nobody would disable it.
update person set keycloak_user_id = @next, updated_at = greatest(@now, updated_at + interval '1 microsecond')
where id = @id and keycloak_user_id = @previous and lower(email) = lower(@email::text) and 'invited' in (status, former_status)
returning status;

-- name: InvitationSent :exec
-- Not if the address has changed since then: the message is in another mailbox.
update person set invited_at = @now::timestamptz, updated_at = greatest(@now, updated_at + interval '1 microsecond')
where id = @id and keycloak_user_id = @keycloak_user_id and lower(email) = lower(@email::text) and status = 'invited';

-- name: SaveSettings :exec
-- What is missing stays as it is. It is no new version of the person: an administrator who edits the name goes on.
update person set locale = coalesce(sqlc.narg(locale), locale), theme = coalesce(sqlc.narg(theme), theme) where id = @id;
