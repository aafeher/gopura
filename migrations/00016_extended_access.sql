-- +goose Up

-- Somebody may keep a role for longer than it was approved at first. Then a new assignment takes the place of the earlier one.
alter table assignment drop constraint assignment_end_reason_check,
  add constraint assignment_end_reason_check check (end_reason in ('expired', 'extended', 'revoked', 'review', 'left'));
