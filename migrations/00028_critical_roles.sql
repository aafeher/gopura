-- +goose Up

-- Whoever approves a request for a critical role has to have signed in a moment ago.
alter table role add column critical boolean not null default false;

grant update (critical) on role to gopura_app;
