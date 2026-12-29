-- +goose Up

alter table person
  -- Missing until the person chooses one. "browser" and "system" are choices too: another device follows them.
  add column locale text check (locale = 'browser' or locale ~ '^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$'),
  add column theme text check (theme in ('system', 'dark', 'light'));

grant update (locale, theme) on person to gopura_app;
