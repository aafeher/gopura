-- +goose Up

-- People can be in the portal before their first sign-in: somebody invites them.
alter table person
  add column status text not null default 'active' check (status in ('invited', 'active', 'leaving', 'left')),
  -- As they were typed in. Unknown for those who came with a sign-in.
  add column given_name text check (given_name <> ''),
  add column family_name text check (family_name <> ''),
  -- When the last invitation was sent. Empty if none was, or if sending failed.
  add column invited_at timestamptz;

-- For the search: "szabo" finds "Szabó". Accents are characters of their own after "nfkd".
create function search_text(value text) returns text
language sql immutable strict parallel safe
return regexp_replace(lower(normalize(value, nfkd)), '[\u0300-\u036f]', '', 'g');

-- The order of the list. The same for everybody, and close to that of every language.
create index person_order on person (display_name collate "und-x-icu", id);

-- An invitation that is sent again gets another account in the sign-in engine: see docs/security.md.
grant update (keycloak_user_id, status, invited_at) on person to gopura_app;

-- Whoever has signed in keeps the account, and is never invited again. Otherwise somebody else could take their place.
-- +goose StatementBegin
create function refuse_another_account() returns trigger
language plpgsql as $$
begin
  raise exception 'only somebody who is invited can get another account' using errcode = 'insufficient_privilege';
end
$$;
-- +goose StatementEnd

create trigger person_keeps_account before update on person
for each row when (
  old.status <> 'invited' and (new.keycloak_user_id <> old.keycloak_user_id or new.status = 'invited')
)
execute function refuse_another_account();
