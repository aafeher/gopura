-- +goose Up

-- If nobody decides about a step, they are reminded once, and later the step is passed on to more people.
alter table request_step add reminded_at timestamptz, add passed_on_at timestamptz;

grant update (reminded_at, passed_on_at) on request_step to gopura_app;
