-- +goose Up

alter table person
  -- The last day of somebody who is going to leave. When it is over, the portal deactivates them.
  add column ends_on date,
  add constraint person_ends_on check (ends_on is null or status <> 'left'),
  -- Who is about to leave can do everything until then, so it is no status of its own.
  drop constraint person_status_check,
  add constraint person_status_check check (status in ('invited', 'active', 'left'));

grant update (ends_on) on person to gopura_app;
