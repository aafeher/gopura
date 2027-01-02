-- +goose Up

-- Where the sign-in engine tells an application that somebody's session has ended. Only some applications know that.
alter table application
  add column logout_url text check (logout_url <> ''),
  add check (logout_url is null or connection = 'oidc');

grant update (logout_url) on application to gopura_app;
