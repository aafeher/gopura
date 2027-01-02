-- name: AddApplication :one
insert into application (
  key, name, description, url, owner_id, connection, entity_id, redirect_uris, logout_url, pkce, signature_algorithm, created_at, updated_at
)
values (
  @key, @name, @description, @url, sqlc.narg(owner_id), @connection, sqlc.narg(entity_id), @redirect_uris, sqlc.narg(logout_url), @pkce, @signature_algorithm, @now, @now
)
returning id;

-- name: AddRole :one
insert into role (application_id, key, name, description, requestable, max_days, critical, created_at, updated_at)
values (@application_id, @key, @name, @description, @requestable, sqlc.narg(max_days), @critical, @now, @now)
returning id;

-- name: AddApprovalStep :exec
insert into approval_step (role_id, position, approver_kind, approver_id, created_at, updated_at)
values (@role_id, @position, @approver_kind, sqlc.narg(approver_id), @now, @now);

-- name: ForgetApprovalSteps :exec
-- Before the new ones are added.
delete from approval_step where role_id = @role_id;

-- name: ApprovalSteps :many
select approver_kind, approver_id from approval_step where role_id = @role_id order by position;

-- name: ApprovalStepsOfApplication :many
select s.role_id, s.approver_kind, s.approver_id, p.display_name as approver_name, p.username as approver_username
from approval_step s join role r on r.id = s.role_id left join person p on p.id = s.approver_id
where r.application_id = @application_id
order by s.role_id, s.position;

-- name: Applications :many
select id, key, name, url, connection, status, (connection = 'manual' or coalesce(keycloak_version = updated_at, false))::boolean as ready
from application
order by key;

-- name: ApplicationByID :one
select a.id, a.key, a.name, a.description, a.url, a.connection, a.status, a.entity_id, a.redirect_uris, a.logout_url, a.pkce, a.signature_algorithm, a.updated_at,
  (a.connection = 'manual' or coalesce(a.keycloak_version = a.updated_at, false))::boolean as ready, a.owner_id, p.display_name as owner_name, p.username as owner_username,
  a.review_months, a.next_review_on, v.id as review_id, v.due_on as review_due_on
from application a left join person p on p.id = a.owner_id left join review v on v.application_id = a.id and v.closed_at is null
where a.id = @id;

-- name: RolesOfApplication :many
-- In the order in which they were added.
select r.id, r.key, r.name, r.description, r.requestable, r.max_days, r.critical
from role r
where r.application_id = @application_id
order by r.id;

-- name: LockApplication :one
-- Its roles too: whoever changes one locks the application first.
select name, description, url, owner_id, connection, entity_id, redirect_uris, logout_url, pkce, signature_algorithm, status, review_months, next_review_on, updated_at
from application where id = @id
for update;

-- name: EditApplication :exec
update application set name = @name, description = @description, url = @url, owner_id = sqlc.narg(owner_id),
  entity_id = sqlc.narg(entity_id), redirect_uris = @redirect_uris, logout_url = sqlc.narg(logout_url), pkce = @pkce, signature_algorithm = @signature_algorithm,
  updated_at = greatest(@now, updated_at + interval '1 microsecond')
where id = @id;

-- name: SetApplicationStatus :exec
update application set status = @status, updated_at = greatest(@now, updated_at + interval '1 microsecond') where id = @id;

-- name: TouchApplication :exec
-- A change of a role is a new version of its application.
update application set updated_at = greatest(@now, updated_at + interval '1 microsecond') where id = @id;

-- name: RoleOfApplication :one
select r.name, r.description, r.requestable, r.max_days, r.critical
from role r
where r.id = @id and r.application_id = @application_id;

-- name: EditRole :exec
update role set name = @name, description = @description, requestable = @requestable, max_days = sqlc.narg(max_days), critical = @critical,
  updated_at = greatest(@now, updated_at + interval '1 microsecond')
where id = @id;

-- name: NoteClient :exec
-- Nobody has edited anything, so the version stays.
update application set keycloak_client_id = @keycloak_client_id::text, keycloak_version = @version::timestamptz where id = @id;

-- name: ForgetVersion :exec
update application set keycloak_version = null where id = @id;

-- name: NoteGroup :exec
update role set keycloak_group_id = @keycloak_group_id::text where id = @id;

-- name: ApplicationIDs :many
-- Those that the sign-in engine has to know.
select id from application where connection <> 'manual' order by key;
