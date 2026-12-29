-- +goose Up

alter table person
  -- Who approves for this person. Circles are refused by the portal, because no single row shows them.
  add column manager_id uuid references person check (manager_id <> id);

create index person_manager_id on person (manager_id);

grant update (given_name, family_name, manager_id) on person to gopura_app;
grant update (ended_at) on portal_role to gopura_app;

-- A role that has ended never comes back to life: whoever gets it again gets a new one.
-- +goose StatementBegin
create function refuse_ended_role() returns trigger
language plpgsql as $$
begin
  raise exception 'a role that has ended does not change' using errcode = 'insufficient_privilege';
end
$$;
-- +goose StatementEnd

create trigger portal_role_ends_once before update on portal_role
for each row when (old.ended_at is not null)
execute function refuse_ended_role();
