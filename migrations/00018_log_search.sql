-- +goose Up

-- Whom and what an entry of the log is about. An ID that is in the entry itself, and not the object of it, is in "after".
create function audit_person(e audit_event) returns uuid
language sql immutable
return case e.object_type when 'person' then e.object_id else coalesce(e.after ->> 'person_id', e.after ->> 'subject_id')::uuid end;

create function audit_role(e audit_event) returns uuid
language sql immutable
return case e.object_type when 'role' then e.object_id else (e.after ->> 'role_id')::uuid end;

create index audit_event_at on audit_event (at);

-- A text in all of its languages, for the search.
create function texts(value jsonb) returns text
language sql immutable
return (select string_agg(t.value, ' ') from jsonb_each_text(value) t);
