-- name: AdoptAccount :exec
-- Sending an invitation again stopped after the new account was there, and before the portal noted it.
-- A user name belongs to one account at a time, so the earlier one is gone.
update person p set keycloak_user_id = @keycloak_user_id, updated_at = @now
where 'invited' in (p.status, p.former_status) and p.username = @username and lower(p.email) = lower(sqlc.narg(email)::text)
  and not exists (select from person where keycloak_user_id = @keycloak_user_id);

-- name: SavePerson :one
-- Adds a person at the first sign-in. Whoever was invited is active now. The names and the address come from the sign-in
-- engine until the portal knows a given name: from then on they are changed in the portal.
insert into person as p (keycloak_user_id, username, email, display_name, given_name, family_name, updated_at)
values (@keycloak_user_id, @username, sqlc.narg(email), @display_name, sqlc.narg(given_name), sqlc.narg(family_name), @now)
on conflict (keycloak_user_id) do update
set username = excluded.username,
  email = case when p.given_name is null then excluded.email else p.email end,
  display_name = case when p.given_name is null then excluded.display_name else p.display_name end,
  given_name = coalesce(p.given_name, excluded.given_name),
  family_name = case when p.given_name is null then excluded.family_name else p.family_name end,
  status = case p.status when 'invited' then 'active' else p.status end,
  -- It is the version for changes, so a sign-in that changes nothing leaves it.
  updated_at = case when p.status = 'invited' or p.username <> excluded.username or p.given_name is null
    then greatest(excluded.updated_at, p.updated_at + interval '1 microsecond') else p.updated_at end
-- An account with another address than the invitation is from before a correction, so it may belong to somebody else.
-- Whoever has left stays out, also until the account in the engine is disabled.
where p.status <> 'left' and (p.status <> 'invited' or lower(p.email) is not distinct from lower(excluded.email))
returning id;

-- name: HasLeft :one
select exists (select from person where keycloak_user_id = @keycloak_user_id and status = 'left')::boolean;

-- name: AddSession :exec
insert into session (token_hash, person_id, keycloak_session_id, tokens_encrypted, signed_in_at, last_seen_at, expires_at)
values (@token_hash, @person_id, @keycloak_session_id, @tokens_encrypted, @signed_in_at, @now, @expires_at);

-- name: OpenSession :one
-- A session that has ended, or was not used for too long, is like none.
select s.person_id, p.display_name,
  -- At every request, so that a role that ends counts at once.
  exists (
    select from portal_role r where r.person_id = p.id and r.role = 'administrator' and r.ended_at is null
  )::boolean as administrator,
  exists (
    select from portal_role r where r.person_id = p.id and r.role = 'auditor' and r.ended_at is null
  )::boolean as auditor, p.locale, p.theme,
  s.tokens_encrypted::bytea as tokens_encrypted, s.signed_in_at, s.last_seen_at, s.expires_at
from session s join person p on p.id = s.person_id
where s.token_hash = @token_hash and s.ended_at is null and s.expires_at > @now and s.last_seen_at > @idle_since;

-- name: TouchSession :execrows
-- Of several requests at the same moment only one changes the row.
update session set last_seen_at = @now
where token_hash = @token_hash and ended_at is null and last_seen_at <= @seen_before and last_seen_at < @now;

-- name: RenewSession :exec
update session set tokens_encrypted = @tokens_encrypted::bytea where token_hash = @token_hash and ended_at is null;

-- name: EndSession :exec
update session set ended_at = @now::timestamptz, tokens_encrypted = null where token_hash = @token_hash and ended_at is null;

-- name: EndSessionsOfPerson :exec
update session set ended_at = @now::timestamptz, tokens_encrypted = null where person_id = @person_id and ended_at is null;

-- name: EndSessionsOfEngine :exec
update session set ended_at = @now::timestamptz, tokens_encrypted = null
where keycloak_session_id = @keycloak_session_id and ended_at is null;

-- name: EndOldSessions :execrows
-- Nobody can use these any more, so their tokens go too.
update session set ended_at = @now::timestamptz, tokens_encrypted = null
where ended_at is null and (expires_at <= @now or last_seen_at <= @idle_since);

-- name: DeleteOldSessions :execrows
delete from session where ended_at <= @ended_before::timestamptz;
