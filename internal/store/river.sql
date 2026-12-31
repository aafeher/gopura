-- For sqlc only, never executed. The part of the table of the job queue that our queries need.
create type river_job_state as enum (
  'available', 'cancelled', 'completed', 'discarded', 'pending', 'retryable', 'running', 'scheduled'
);

create table river_job (
  id bigserial primary key,
  state river_job_state not null,
  kind text not null,
  errors jsonb[],
  created_at timestamptz not null default now(),
  finalized_at timestamptz
);
