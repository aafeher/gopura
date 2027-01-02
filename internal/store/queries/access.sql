-- name: RequestableRoles :many
-- In the order in which an administrator made them. The application of a role comes with each of them.
select r.id, r.name, r.description, r.max_days, a.id as application_id, a.name as application_name,
  a.description as application_description, a.url as application_url, a.key as application_key,
  coalesce((
    select q.id::text from access_request q where q.role_id = r.id and q.subject_id = @person_id and q.status = 'pending'
  ), '')::text as pending_id,
  g.valid_until as held_until
from role r join application a on a.id = r.application_id
  left join assignment g on g.role_id = r.id and g.person_id = @person_id and g.ended_at is null
where r.requestable and a.status = 'active'
order by a.key, r.id;

-- name: RoleToRequest :one
-- Everything that the rules need to know about a new request. Somebody who is deactivated at the same moment gets none:
-- the lock waits for that, and then there is no row. A change of the role waits too, so that the steps of the request are
-- those that were checked.
select (r.requestable and a.status = 'active')::boolean as requestable, r.max_days, a.id as application_id,
  m.id as manager_id, coalesce(m.status = 'active', false)::boolean as manager_active,
  o.id as owner_id, coalesce(o.status = 'active', false)::boolean as owner_active,
  exists (
    select from portal_role t join person x on x.id = t.person_id
    where t.role = 'administrator' and t.ended_at is null and x.status = 'active' and x.id not in (@subject_id, @requester_id)
  )::boolean as other_administrator,
  g.valid_until as held_until
from role r
  join application a on a.id = r.application_id
  join person p on p.id = @subject_id and p.status = 'active'
  left join person m on m.id = p.manager_id
  left join person o on o.id = a.owner_id
  left join assignment g on g.role_id = r.id and g.person_id = p.id and g.ended_at is null
where r.id = @role_id
for share of p, r;

-- name: StepsToRequest :many
select s.approver_kind, c.id as chosen_id, coalesce(c.status = 'active', false)::boolean as chosen_active
from approval_step s left join person c on c.id = s.approver_id
where s.role_id = @role_id
order by s.position;

-- name: AddRequestSteps :exec
insert into request_step (request_id, position, approver_kind, approver_id, created_at)
select @request_id, position, approver_kind, approver_id, @now::timestamptz from approval_step where role_id = @role_id;

-- name: NoteReminder :exec
update request_step set reminded_at = @now::timestamptz where request_id = @request_id and position = @position;

-- name: NoteOthersAsked :exec
update request_step set passed_on_at = @now::timestamptz where request_id = @request_id and position = @position;

-- name: AddAccessRequest :one
insert into access_request (requester_id, subject_id, role_id, reason, valid_until, created_at)
values (@requester_id, @subject_id, @role_id, @reason, @valid_until, @now)
returning id;

-- name: AccessRequests :many
-- Newest first, one more than a page. The person has made them, or they are about them. Without a person it is everybody.
-- The step is the one that it waits for, or that it ended with, unless the question is about a certain one.
select q.id, q.reason, q.valid_until, q.status, q.created_at, q.closed_at, q.requester_id, q.subject_id,
  p.display_name as subject_name, p.username as subject_username,
  r.id as role_id, r.name as role_name, r.critical, a.id as application_id, a.name as application_name, a.status as application_status, s.approver_kind, s.position as step,
  (s.reminded_at is not null)::boolean as reminded, (s.passed_on_at is not null)::boolean as passed_on,
  coalesce((select max(d.decided_at) from decision d where d.request_id = q.id), q.created_at)::timestamptz as waits_since,
  (select count(*) from request_step e where e.request_id = q.id)::integer as steps,
  m.id as manager_id, m.display_name as manager_name, m.username as manager_username, coalesce(m.status = 'active', false)::boolean as manager_active,
  o.id as owner_id, o.display_name as owner_name, o.username as owner_username, coalesce(o.status = 'active', false)::boolean as owner_active,
  c.id as chosen_id, c.display_name as chosen_name, c.username as chosen_username, coalesce(c.status = 'active', false)::boolean as chosen_active,
  g.valid_until as held_until
from access_request q
  join person p on p.id = q.subject_id
  join role r on r.id = q.role_id
  join application a on a.id = r.application_id
  join request_step s on s.request_id = q.id and s.position = coalesce(sqlc.narg(at_step)::integer, least(
    (select count(*) from decision d where d.request_id = q.id and d.result = 'approve') + 1,
    (select count(*) from request_step e where e.request_id = q.id)
  ))
  left join person m on m.id = p.manager_id
  left join person o on o.id = a.owner_id
  left join person c on c.id = s.approver_id
  left join assignment g on g.role_id = r.id and g.person_id = p.id and g.ended_at is null
where (sqlc.narg(person_id)::uuid is null or sqlc.narg(person_id)::uuid in (q.requester_id, q.subject_id))
  and (sqlc.narg(only_id)::uuid is null or q.id = sqlc.narg(only_id)::uuid)
  and (sqlc.narg(before_id)::uuid is null or q.id < sqlc.narg(before_id)::uuid)
  and (not @only_pending::boolean or q.status = 'pending')
order by q.id desc
limit sqlc.narg(most)::bigint;

-- name: DecisionsAbout :many
select d.request_id, d.position, d.result, d.comment, d.decided_at, x.id as approver_id, x.display_name as approver_name, x.username as approver_username
from decision d join person x on x.id = d.approver_id
where d.request_id = any(@request_ids::uuid[])
order by d.request_id, d.position;

-- name: LockAccessRequest :one
select requester_id, subject_id, role_id, valid_until, status from access_request where id = @id for update;

-- name: CloseAccessRequest :exec
update access_request set status = @status, closed_at = @now::timestamptz where id = @id;

-- name: CancelRequestsAbout :many
update access_request set status = 'cancelled', closed_at = @now::timestamptz
where status = 'pending' and @person_id in (subject_id, requester_id)
returning id, subject_id, role_id;

-- name: CancelRequestsThatAreOver :many
-- Nobody could approve them any more.
update access_request set status = 'cancelled', closed_at = @now::timestamptz
where status = 'pending' and valid_until < @today
returning id, subject_id, role_id;

-- name: AddDecision :exec
insert into decision (request_id, position, approver_id, result, comment, decided_at)
values (@request_id, @position, @approver_id, @result, @comment, @now);

-- name: EndExtended :many
-- There is at most one. It ends only for something that lasts longer.
update assignment set ended_at = @now::timestamptz, end_reason = 'extended'
where person_id = @person_id and role_id = @role_id and ended_at is null and valid_until < @valid_until
returning id;

-- name: AddAssignment :one
insert into assignment (person_id, role_id, request_id, valid_from, valid_until)
values (@person_id, @role_id, @request_id, @now, @valid_until)
returning id;

-- name: AddWorkItem :one
insert into work_item (assignment_id, kind, created_at) values (@assignment_id, @kind, @now) returning id;

-- name: FinishWorkItems :exec
update work_item set status = 'done', done_at = @now::timestamptz where id = any(@ids::uuid[]) and status = 'open';

-- name: EndExpired :many
-- The oldest first, and not all at once.
update assignment set ended_at = @now::timestamptz, end_reason = 'expired'
where id in (
  select g.id from assignment g where g.ended_at is null and g.valid_until < @today order by g.valid_until, g.id limit @most for update
)
returning id, person_id, role_id;

-- name: EndAssignmentsOf :many
-- In the same order as above, so that the two never wait for each other.
update assignment set ended_at = @now::timestamptz, end_reason = 'left'
where id in (select g.id from assignment g where g.ended_at is null and g.person_id = @person_id order by g.valid_until, g.id for update)
returning id, role_id;

-- name: AssignmentsOf :many
-- What somebody has now. It is ready if nobody has to set it up by hand any more, or if the sign-in engine knows it. After an extension it does already, because it was
-- told about the assignment before, and not that the role has ended.
select g.id, g.valid_from, g.valid_until, r.id as role_id, r.name as role_name,
  a.id as application_id, a.name as application_name, a.url as application_url, a.status as application_status, a.connection,
  r.requestable, r.max_days, exists (
    select from access_request q where q.role_id = r.id and q.subject_id = g.person_id and q.status = 'pending'
  )::boolean as pending,
  exists (
    select from role_exclusion x join assignment h on h.person_id = g.person_id and h.ended_at is null
    where x.ended_at is null and x.role_a_id = least(r.id, h.role_id) and x.role_b_id = greatest(r.id, h.role_id)
  )::boolean as excluded,
  case when a.connection = 'manual' then not exists (
    select from work_item w join assignment e on e.id = w.assignment_id
    where e.person_id = g.person_id and e.role_id = g.role_id and w.kind = 'manual_add' and w.status = 'open'
  ) else exists (
    select from work_item w join assignment e on e.id = w.assignment_id
    where e.person_id = g.person_id and e.role_id = g.role_id and w.kind = 'keycloak_add' and w.status = 'done' and (e.id = g.id or not exists (
      select from work_item gone join assignment o on o.id = gone.assignment_id
      where o.person_id = g.person_id and o.role_id = g.role_id and gone.kind = 'keycloak_remove' and gone.done_at >= w.done_at
    ))
  ) end::boolean as ready
from assignment g join role r on r.id = g.role_id join application a on a.id = r.application_id
where g.person_id = @person_id and g.ended_at is null
order by a.key, r.id;

-- name: Membership :one
-- What the sign-in engine should know about a person and a role.
select p.keycloak_user_id, r.key as role_key, a.key as application_key, g.id as assignment_id, array(
    select w.id from work_item w join assignment e on e.id = w.assignment_id
    where e.person_id = p.id and e.role_id = r.id and w.status = 'open' order by w.id
  )::uuid[] as open_items
from person p join role r on r.id = @role_id join application a on a.id = r.application_id
  left join assignment g on g.person_id = p.id and g.role_id = r.id and g.ended_at is null
where p.id = @person_id;

-- name: AdministratorsBut :many
-- Who decides if nobody else can.
select p.id from portal_role r join person p on p.id = r.person_id
where r.role = 'administrator' and r.ended_at is null and p.status = 'active' and p.id <> all(@but::uuid[])
order by p.id;

-- name: Recipient :one
select email, coalesce(locale, '')::text as locale, status from person where id = @id;
