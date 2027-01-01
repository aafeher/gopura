-- name: LogLinks :many
-- With the columns themselves. Not with audit_content: the owner of the database could change it.
select l.position, l.previous_hash, l.hash,
  e.sequence, e.at, e.actor_id, e.action, e.object_type, e.object_id, e.before, e.after, e.created_at
from audit_link l join audit_event e on e.sequence = l.sequence
where l.position > @after order by l.position limit @most;

-- name: LogEntriesWithoutLink :one
select count(*) from audit_event e where not exists (select from audit_link l where l.sequence = e.sequence);

-- name: Checkpoints :many
select position, hash, at, key_id, signature from audit_checkpoint where position > @after order by position limit @most;

-- name: AddCheckpoint :exec
-- Two copies of the portal may be at the same place.
insert into audit_checkpoint (position, hash, at, key_id, signature) values (@position, @hash, @at, @key_id, @signature)
on conflict (position) do nothing;

-- name: LogEntries :many
-- Newest first, one more than a page. Every word has to be in the name of somebody or something that the entry is about.
-- First the words are looked for in the names, which are few, so that the entries, which are many, only compare IDs.
with names as materialized (
  select word,
    array(select p.id from person p where position(search_text(word) in search_text(p.display_name || ' ' || p.username)) > 0) as people,
    array(select a.id from application a where position(search_text(word) in search_text(a.key || ' ' || texts(a.name))) > 0) as applications,
    array(
      select r.id from role r join application a on a.id = r.application_id
      where position(search_text(word) in search_text(concat_ws(' ', r.key, texts(r.name), a.key, texts(a.name)))) > 0
    ) as roles
  from unnest(@words::text[]) word
)
select e.sequence, e.at, e.action, e.before, e.after,
  x.id as actor_id, x.display_name as actor_name, x.username as actor_username,
  p.id as person_id, p.display_name as person_name, p.username as person_username,
  i.id as in_place_of_id, i.display_name as in_place_of_name, i.username as in_place_of_username,
  a.id as application_id, a.name as application_name, r.id as role_id, r.name as role_name,
  l.position, l.hash
from audit_event e
  left join audit_link l on l.sequence = e.sequence
  left join person x on x.id = e.actor_id
  left join person p on p.id = audit_person(e)
  left join person i on i.id = (e.after ->> 'in_place_of')::uuid
  left join role r on r.id = audit_role(e)
  left join application a on a.id = case e.object_type when 'application' then e.object_id else r.application_id end
where (sqlc.narg(only)::bigint is null or e.sequence = sqlc.narg(only)::bigint)
  and (sqlc.narg(before)::bigint is null or e.sequence < sqlc.narg(before)::bigint)
  and (@kind::text = '' or split_part(e.action, '.', 1) = @kind::text)
  and (sqlc.narg(since)::timestamptz is null or e.at >= sqlc.narg(since)::timestamptz)
  and (sqlc.narg(until)::timestamptz is null or e.at < sqlc.narg(until)::timestamptz)
  and not exists (
    select from names n
    where (x.id = any(n.people) or p.id = any(n.people) or a.id = any(n.applications) or r.id = any(n.roles)
      or i.id = any(n.people) or (coalesce(e.after, e.before) ->> 'deputy_id')::uuid = any(n.people)
      or (coalesce(e.after, e.before) ->> 'other_role_id')::uuid = any(n.roles)) is not true
  )
order by e.sequence desc
limit @most;

-- name: PeopleNames :many
select id, display_name, username from person where id = any(@ids::uuid[]);
