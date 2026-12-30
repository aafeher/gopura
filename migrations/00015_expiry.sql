-- +goose Up

-- What ends next. A job looks for it.
create index assignment_valid_until on assignment (valid_until) where ended_at is null;

-- +goose StatementBegin
create function refuse_ended_assignment() returns trigger
language plpgsql as $$
begin
  raise exception 'an assignment that has ended does not change' using errcode = 'insufficient_privilege';
end
$$;
-- +goose StatementEnd

create trigger assignment_ends_once before update on assignment
for each row when (old.ended_at is not null)
execute function refuse_ended_assignment();

grant update (ended_at, end_reason) on assignment to gopura_app;
