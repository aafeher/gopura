-- name: OpenJobs :one
-- An age too, because the first attempts follow within seconds. The check of the log is reported in another way.
select
  count(*) filter (where state not in ('completed', 'cancelled', 'discarded')) as open,
  count(*) filter (
    where state not in ('completed', 'cancelled', 'discarded')
      and cardinality(errors) >= 5 and created_at < now() - interval '10 minutes'
  ) as failing,
  count(*) filter (where state = 'discarded' and kind <> 'checkpoint') as given_up
from river_job;

-- name: LastLogCheck :one
-- The last one that came to a result. One that failed says nothing about the log.
select (state = 'cancelled')::boolean as broken, finalized_at::timestamptz as at
from river_job
where kind = 'checkpoint' and state in ('completed', 'cancelled')
order by finalized_at desc
limit 1;
