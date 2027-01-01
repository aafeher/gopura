-- The report says how it was between two moments, which are the beginning and the end of a day. Whatever came later is left out.

-- name: ReportAccess :many
-- Who had a role, or still had it because nobody had taken it away yet. An access that was extended counts once, from its beginning:
-- its parts follow each other without a gap.
with recursive part (whole_id, id, valid_from) as (
  select g.id, g.id, g.valid_from from assignment g where g.valid_from < @until::timestamptz
  union all
  select n.whole_id, e.id, e.valid_from
  from part n join assignment l on l.id = n.id
    join assignment e on e.person_id = l.person_id and e.role_id = l.role_id and e.end_reason = 'extended' and e.ended_at = l.valid_from and e.valid_from < l.valid_from
), whole as (
  select whole_id, min(valid_from)::timestamptz as began_at, array_agg(id) as parts from part group by whole_id
)
select g.id, a.id as application_id, r.id as role_id, r.name as role_name, p.id as person_id, p.display_name as person_name, p.username as person_username,
  h.began_at, g.valid_until, g.ended_at, g.end_reason,
  -- Nobody had given it to them by then, or before it ended. One task or job is enough for all parts.
  (exists (
    select from work_item w where w.assignment_id = any(h.parts) and w.kind in ('keycloak_add', 'manual_add')
  ) and not exists (
    select from work_item w
    where w.assignment_id = any(h.parts) and w.kind in ('keycloak_add', 'manual_add') and w.status = 'done' and w.done_at < @until::timestamptz
      and (g.ended_at is null or w.done_at <= g.ended_at)
  ))::boolean as waits,
  v.decided_at as confirmed_at, c.id as confirmed_by_id, c.display_name as confirmed_by_name, c.username as confirmed_by_username
from assignment g join whole h on h.whole_id = g.id join role r on r.id = g.role_id join application a on a.id = r.application_id join person p on p.id = g.person_id
  left join lateral (
    select i.decided_at, i.reviewer_id from review_item i
    where i.assignment_id = g.id and i.result = 'keep' and i.decided_at < @until::timestamptz order by i.decided_at desc limit 1
  ) v on true
  left join person c on c.id = v.reviewer_id
where g.valid_from < @until::timestamptz
  and not (g.end_reason is not distinct from 'extended' and g.ended_at < @until::timestamptz)
  and (g.ended_at is null or g.ended_at >= @since::timestamptz or exists (
    select from work_item w
    where w.assignment_id = g.id and w.kind in ('keycloak_remove', 'manual_remove') and (w.done_at is null or w.done_at >= @since::timestamptz
      -- A new approval came before somebody had taken it away. What was there stayed until the new task was done.
      or w.status = 'replaced' and exists (
        select from work_item x join assignment e on e.id = x.assignment_id
        where e.person_id = g.person_id and e.role_id = g.role_id and x.kind = 'manual_add' and x.created_at = w.done_at
          and (x.done_at is null or x.done_at >= @since::timestamptz)
      ))
  ))
order by a.key, p.display_name collate "und-x-icu", p.id, r.key, g.valid_from, g.id;

-- name: ReportApprovals :many
-- Who approved what ReportAccess returns, step by step.
select g.id as assignment_id, d.decided_at, p.id as person_id, p.display_name as person_name, p.username as person_username
from assignment g join decision d on d.request_id = g.request_id join person p on p.id = d.approver_id
where g.id = any(@ids::uuid[]) and d.result = 'approve'
order by g.id, d.position;

-- name: ReportApplications :many
-- All that were there, with what the log says about their use at that time.
select a.id, a.name, a.connection, coalesce((
    select e.action = 'application.retired' from audit_event e
    where e.object_type = 'application' and e.object_id = a.id and e.action in ('application.retired', 'application.reinstated') and e.at < @until::timestamptz
    order by e.sequence desc limit 1
  ), false)::boolean as retired
from application a where a.created_at < @until::timestamptz order by a.key;

-- name: ReportPortalRoles :many
select q.role, q.created_at, q.ended_at, p.id as person_id, p.display_name as person_name, p.username as person_username
from portal_role q join person p on p.id = q.person_id
where q.created_at < @until::timestamptz and (q.ended_at is null or q.ended_at >= @since::timestamptz)
order by q.role, p.display_name collate "und-x-icu", p.id, q.created_at;

-- name: ReportDifferences :one
-- How many differences between the approved access and the real one were known.
select count(*) from drift d where d.detected_at < @until::timestamptz and (d.resolved_at is null or d.resolved_at >= @since::timestamptz);

-- name: ReportDriftCheck :one
select finished_at from drift_check where finished_at < @until::timestamptz order by finished_at desc limit 1;
