-- name: SchemaVersion :one
select coalesce(max(version_id), 0)::bigint from goose_db_version where is_applied;

-- name: RoleRights :one
-- What the current role may do, although the portal must not.
select
  (r.rolsuper or r.rolcreaterole or r.rolcreatedb or r.rolreplication or r.rolbypassrls)::boolean as server,
  -- "set role" gives all rights of the other role, even if they are not inherited.
  exists (
    select from pg_catalog.pg_roles other where other.oid <> r.oid and pg_has_role(other.oid, 'member')
  )::boolean as other_roles,
  (
    exists (select from pg_catalog.pg_class c where c.relowner = r.oid)
    or exists (select from pg_catalog.pg_namespace n where n.nspowner = r.oid)
    or exists (select from pg_catalog.pg_database d where d.datdba = r.oid)
  )::boolean as owner,
  (
    has_database_privilege(current_database(), 'create')
    or exists (select from pg_catalog.pg_namespace n where has_schema_privilege(n.oid, 'create'))
  )::boolean as create_objects,
  exists (
    select from pg_catalog.pg_class c join pg_catalog.pg_namespace n on n.oid = c.relnamespace
    where c.relkind in ('r', 'p') and n.nspname not in ('pg_catalog', 'information_schema') and (
      has_table_privilege(c.oid, 'truncate, trigger')
      or (c.relname = 'goose_db_version' and has_table_privilege(c.oid, 'insert, update, delete'))
    )
  )::boolean as change_tables
from pg_catalog.pg_roles r
where r.rolname = current_user;
