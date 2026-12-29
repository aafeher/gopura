-- name: AdoptAccount :exec
-- Sending an invitation again stopped after the new account was there, and before the portal noted it.
-- A user name belongs to one account at a time, so the earlier one is gone.
update person p set keycloak_user_id = @keycloak_user_id, updated_at = @now
where p.status = 'invited' and p.username = @username and lower(p.email) = lower(sqlc.narg(email)::text)
  and not exists (select from person where keycloak_user_id = @keycloak_user_id);

-- name: SavePerson :one
-- Adds a person at the first sign-in, and takes over changed names at every later one. Whoever was invited is active now.
insert into person (keycloak_user_id, username, email, display_name, updated_at)
values (@keycloak_user_id, @username, sqlc.narg(email), @display_name, @now)
on conflict (keycloak_user_id) do update
set username = excluded.username, email = excluded.email, display_name = excluded.display_name, updated_at = excluded.updated_at,
  status = case person.status when 'invited' then 'active' else person.status end
returning id;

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

-- name: EndSessionsOfEngine :exec
update session set ended_at = @now::timestamptz, tokens_encrypted = null
where keycloak_session_id = @keycloak_session_id and ended_at is null;

-- name: EndOldSessions :execrows
-- Nobody can use these any more, so their tokens go too.
update session set ended_at = @now::timestamptz, tokens_encrypted = null
where ended_at is null and (expires_at <= @now or last_seen_at <= @idle_since);

-- name: DeleteOldSessions :execrows
delete from session where ended_at <= @ended_before::timestamptz;
