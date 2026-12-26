-- +goose Up

-- The role gopura owns the schema and runs migrations. The role gopura_app runs the portal.
-- There are no default rights on purpose: each migration grants what the portal needs on its tables.
grant usage on schema public to gopura_app;

-- The portal compares the version of the schema with its own.
grant select on goose_db_version to gopura_app;
