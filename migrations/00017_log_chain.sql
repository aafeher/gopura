-- +goose Up

-- The chain over the log. Each link covers the one before it, so nobody can change, remove or add an entry in the middle without
-- all later links becoming wrong. The position is the order in which the transactions ended, without gaps. The sequence of the
-- entries can have gaps, and one can end before an earlier one.
create table audit_link (
  position bigint primary key check (position > 0),
  sequence bigint not null unique references audit_event,
  previous_hash bytea not null check (length(previous_hash) = 32),
  hash bytea not null check (length(hash) = 32),
  created_at timestamptz not null default now()
);

-- What a link covers: every column with its length in bytes, so the text has only one meaning. The portal builds the same text by
-- itself when it checks the log, see internal/audit. This form must stay as it is, or the links that exist become wrong.
create function audit_field(value text) returns text
language sql immutable
return coalesce(octet_length(value) || ':' || value, '-') || E'\n';

create function audit_content(e audit_event) returns text
language sql stable
return audit_field(e.sequence::text)
  || audit_field((extract(epoch from e.at) * 1000000)::bigint::text)
  || audit_field(e.actor_id::text)
  || audit_field(e.action)
  || audit_field(e.object_type)
  || audit_field(e.object_id::text)
  || audit_field(e.before::text)
  || audit_field(e.after::text)
  || audit_field((extract(epoch from e.created_at) * 1000000)::bigint::text);

-- +goose StatementBegin
create function add_audit_link(e audit_event) returns void
language plpgsql as $$
declare
  last audit_link;
  previous bytea;
begin
  -- One after the other. This is the last thing that a transaction does, so nobody waits for long, or for each other.
  perform pg_advisory_xact_lock('audit_link'::regclass::oid::bigint);
  select * into last from audit_link order by position desc limit 1;
  previous := coalesce(last.hash, decode(repeat('00', 32), 'hex'));
  insert into audit_link (position, sequence, previous_hash, hash)
  values (coalesce(last.position, 0) + 1, e.sequence, previous, sha256(previous || convert_to(audit_content(e), 'UTF8')));
end
$$;

-- With the rights of the owner: the running portal cannot write a link by itself.
create function link_audit_event() returns trigger
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  perform add_audit_link(new);
  return null;
end
$$;

do $$
declare
  e audit_event;
begin
  for e in select * from audit_event order by sequence loop
    perform add_audit_link(e);
  end loop;
end
$$;
-- +goose StatementEnd

create constraint trigger audit_event_link after insert on audit_event
deferrable initially deferred
for each row execute function link_audit_event();

-- Who can write to the database as its owner could make a new chain. So the portal signs how far it is.
create table audit_checkpoint (
  position bigint primary key references audit_link,
  hash bytea not null check (length(hash) = 32),
  at timestamptz not null,
  key_id text not null,
  signature bytea not null check (length(signature) = 64),
  created_at timestamptz not null default now()
);

revoke execute on function add_audit_link, link_audit_event from public;
grant select on audit_link to gopura_app;
grant select, insert on audit_checkpoint to gopura_app;
