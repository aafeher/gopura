-- name: ConnectionOfRole :one
-- Whether the sign-in engine is told about a role, or a person sets it up.
select a.id as application_id, a.connection from role r join application a on a.id = r.application_id where r.id = @role_id;

-- name: ReplaceTasks :exec
-- What they ask for is not wanted any more.
update work_item set status = 'replaced', done_at = @now::timestamptz
where status = 'open' and kind in ('manual_add', 'manual_remove') and assignment_id in (
  select g.id from assignment g where g.person_id = @person_id and g.role_id = @role_id
);

-- name: Tasks :many
-- The open ones, or one that is closed too. What waits longest is the first.
select w.id, (w.kind = 'manual_add')::boolean as gives, w.status, w.done_by_id, w.created_at, g.id as assignment_id,
  p.id as person_id, p.display_name as person_name, p.username as person_username,
  r.id as role_id, r.name as role_name, a.id as application_id, a.name as application_name, a.url as application_url
from work_item w
  join assignment g on g.id = w.assignment_id
  join person p on p.id = g.person_id
  join role r on r.id = g.role_id
  join application a on a.id = r.application_id
where w.kind in ('manual_add', 'manual_remove')
  and case when sqlc.narg(only_id)::uuid is null then w.status = 'open' else w.id = sqlc.narg(only_id)::uuid end
  -- With a person, only what they own or do today in the place of the owner.
  and (sqlc.narg(doer_id)::uuid is null or a.owner_id = sqlc.narg(doer_id)::uuid or exists (
    select from deputy d
    where d.person_id = a.owner_id and d.deputy_id = sqlc.narg(doer_id)::uuid and d.ended_at is null
      and @today::date between d.valid_from and d.valid_until
  ))
order by w.created_at, w.id;

-- name: LockTask :exec
-- So that a second click waits, and then sees what the first one has done.
select id from work_item where id = @id for update;

-- name: FinishTask :execrows
update work_item set status = 'done', done_at = greatest(@now::timestamptz, created_at), done_by_id = @actor_id where id = @id and status = 'open';

-- name: TaskDoers :many
-- Who has to do what is open in an application: the owner, and today's deputy. Nobody if they have left.
select p.id from application a join person p on p.id = a.owner_id or p.id in (
  select d.deputy_id from deputy d where d.person_id = a.owner_id and d.ended_at is null and @today::date between d.valid_from and d.valid_until
)
where a.id = @application_id and p.status = 'active'
order by p.id;

-- name: TasksToRemindOf :many
-- Whose tasks have waited for some days. Each of them is noted only once. One that is being done or replaced at this moment is
-- skipped: whoever does that could be waiting for another one of these.
with due as (
  select w.id from work_item w
  where w.status = 'open' and w.kind in ('manual_add', 'manual_remove') and w.reminded_at is null and w.created_at <= @since::timestamptz
  order by w.id for update skip locked
)
update work_item w set reminded_at = @now::timestamptz
from due, assignment g, role r
where w.id = due.id and g.id = w.assignment_id and r.id = g.role_id
returning r.application_id;
