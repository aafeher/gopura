-- +goose Up

-- Sessions that ended long ago are deleted. A right cannot say "only those", so the query does.
grant delete on session to gopura_app;
