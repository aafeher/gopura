-- name: AddApplication :one
insert into application (
  key, name, description, url, owner_id, connection, redirect_uris, pkce, signature_algorithm, created_at, updated_at
)
values (
  @key, @name, @description, @url, sqlc.narg(owner_id), 'oidc', @redirect_uris, @pkce, @signature_algorithm, @now, @now
)
returning id;

-- name: AddRole :one
insert into role (application_id, key, name, description, created_at, updated_at)
values (@application_id, @key, @name, @description, @now, @now)
returning id;

-- name: Applications :many
select a.id, a.key, a.name, a.url, a.status,
  (a.keycloak_client_id is not null and not exists (
    select from role r where r.application_id = a.id and r.keycloak_group_id is null
  ))::boolean as ready
from application a
order by a.key;

-- name: ApplicationByID :one
select a.id, a.key, a.name, a.description, a.url, a.status, a.redirect_uris, a.pkce, a.signature_algorithm, a.updated_at,
  a.keycloak_client_id, a.owner_id, p.display_name as owner_name, p.username as owner_username
from application a left join person p on p.id = a.owner_id
where a.id = @id;

-- name: RolesOfApplication :many
-- In the order in which they were added.
select id, key, name, description, keycloak_group_id from role where application_id = @application_id order by id;

-- name: NoteClient :exec
-- Nobody has edited anything, so the version stays.
update application set keycloak_client_id = @keycloak_client_id::text where id = @id;

-- name: NoteGroup :exec
update role set keycloak_group_id = @keycloak_group_id::text where id = @id;
