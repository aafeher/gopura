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
