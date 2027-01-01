-- +goose Up

-- An application without OIDC and SAML: somebody sets the access up there by hand, and the sign-in engine never hears of it.
alter table application add check (connection <> 'manual' or (cardinality(redirect_uris) = 0 and keycloak_client_id is null));

alter table work_item drop constraint work_item_kind_check, drop constraint work_item_status_check, drop constraint work_item_check;
alter table work_item
  add column done_by_id uuid references person,
  -- When those who have to do it were reminded.
  add column reminded_at timestamptz,
  add check (kind in ('keycloak_add', 'keycloak_remove', 'manual_add', 'manual_remove')),
  -- Replaced: a newer task about the same person and role says what is to be done now.
  add check (status in ('open', 'done', 'replaced')),
  -- When it was done or replaced.
  add check ((status = 'open') = (done_at is null)),
  add check ((done_by_id is not null) = (status = 'done' and kind in ('manual_add', 'manual_remove')));

create index work_item_open on work_item (created_at) where status = 'open';
create index work_item_done_by on work_item (done_by_id);

grant update (done_by_id, reminded_at) on work_item to gopura_app;
