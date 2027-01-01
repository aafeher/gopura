-- name: SetReviewMonths :exec
update application set review_months = sqlc.narg(months)::integer,
  next_review_on = (@today::date + make_interval(months => sqlc.narg(months)::integer))::date
where id = @id;

-- name: PlanNextReview :exec
-- Without a schedule it stays empty.
update application set next_review_on = (@today::date + make_interval(months => review_months))::date where id = @id;

-- name: ReviewsToBegin :many
-- Nobody gets into a retired application, unless people set the access up there.
select a.id from application a
where a.next_review_on <= @today::date and (a.status = 'active' or a.connection = 'manual')
  and not exists (select from review v where v.application_id = a.id and v.closed_at is null)
order by a.id;

-- name: AddReview :one
insert into review (application_id, starts_on, due_on, created_at, updated_at) values (@application_id, @starts_on, @due_on, @now, @now)
returning id;

-- name: AddReviewItems :execrows
-- Everything that somebody has now. The order is the one in which access expires, so that the two never wait for each other.
insert into review_item (review_id, assignment_id, created_at)
select @review_id::uuid, g.id, @now::timestamptz
from assignment g join role r on r.id = g.role_id
where r.application_id = @application_id and g.ended_at is null
order by g.valid_until, g.id;

-- name: LockReview :one
select id from review where id = @id for update;

-- name: Reviews :many
-- The open ones, or one that is closed too. What is due first is the first.
select v.id, v.starts_on, v.due_on, v.closed_at, (v.reminded_at is not null)::boolean as reminded, (v.warned_at is not null)::boolean as warned,
  a.id as application_id, a.name as application_name,
  o.id as owner_id, o.display_name as owner_name, o.username as owner_username, coalesce(o.status = 'active', false)::boolean as owner_active
from review v
  join application a on a.id = v.application_id
  left join person o on o.id = a.owner_id
where case when sqlc.narg(only_id)::uuid is null then v.closed_at is null else v.id = sqlc.narg(only_id)::uuid end
  -- With a person, only what they own or decide about today in the place of the owner.
  and (sqlc.narg(person_id)::uuid is null or a.owner_id = sqlc.narg(person_id)::uuid or exists (
    select from deputy d
    where d.person_id = a.owner_id and d.deputy_id = sqlc.narg(person_id)::uuid and d.ended_at is null
      and @today::date between d.valid_from and d.valid_until
  ))
order by v.due_on, v.id;

-- name: ReviewItems :many
-- Not those that have ended before anybody decided: there is nothing to decide any more.
select i.review_id, i.assignment_id, coalesce(i.result, '')::text as result, i.decided_at, g.valid_from, g.valid_until,
  p.id as person_id, p.display_name as person_name, p.username as person_username, r.id as role_id, r.name as role_name,
  x.id as reviewer_id, x.display_name as reviewer_name, x.username as reviewer_username
from review_item i
  join assignment g on g.id = i.assignment_id
  join person p on p.id = g.person_id
  join role r on r.id = g.role_id
  left join person x on x.id = i.reviewer_id
where i.review_id = any(@review_ids::uuid[]) and (i.result is not null or g.ended_at is null)
order by i.review_id, p.display_name collate "und-x-icu", p.id, r.id;

-- name: NoteReview :exec
update review_item set result = @result, reviewer_id = @reviewer_id, decided_at = @now::timestamptz
where review_id = @review_id and assignment_id = @assignment_id and result is null;

-- name: LockReviewed :one
-- If it has just ended, there is nothing to keep.
select id from assignment where id = @id and ended_at is null for no key update;

-- name: EndReviewed :one
update assignment set ended_at = @now::timestamptz, end_reason = 'review' where id = @id and ended_at is null
returning id, person_id, role_id;

-- name: EndUnconfirmed :many
-- In the same order as when they expire, so that the two never wait for each other.
update assignment set ended_at = @now::timestamptz, end_reason = 'review'
where id in (
  select g.id from assignment g
  where g.id = any(@ids::uuid[]) and g.ended_at is null
  order by g.valid_until, g.id for update of g
)
returning id, person_id, role_id;

-- name: NoteUnconfirmed :exec
update review_item set result = 'remove', decided_at = @now::timestamptz
where review_id = @review_id and assignment_id = any(@assignment_ids::uuid[]);

-- name: NoteReviewReminder :exec
update review set reminded_at = @now::timestamptz, updated_at = @now::timestamptz where id = @id;

-- name: NoteReviewWarning :exec
update review set warned_at = @now::timestamptz, due_on = @due_on, updated_at = @now::timestamptz where id = @id;

-- name: CloseReview :exec
update review set closed_at = @now::timestamptz, updated_at = @now::timestamptz where id = @id;
