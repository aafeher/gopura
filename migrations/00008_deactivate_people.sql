-- +goose Up

-- The number before this one belongs to the tables of the job queue. The queue makes them itself: see internal/store/migrate.go.
grant select, insert, update, delete on river_job, river_queue, river_leader to gopura_app;
grant usage on sequence river_job_id_seq to gopura_app;

alter table person
  -- What somebody who has left was before, and becomes again when they return.
  add column former_status text check (former_status in ('invited', 'active')),
  add constraint person_former_status check ((status = 'left') = (former_status is not null));

grant update (former_status) on person to gopura_app;

-- Whoever has never signed in stays somebody who is invited, also after leaving.
drop trigger person_keeps_account on person;
create trigger person_keeps_account before update on person
for each row when (
  old.status <> 'invited' and old.former_status is distinct from 'invited'
  and (new.keycloak_user_id <> old.keycloak_user_id or new.status = 'invited' or new.former_status = 'invited')
)
execute function refuse_another_account();
