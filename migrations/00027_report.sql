-- +goose Up

-- The report asks when an application was taken out of use. The log is kept for ever, and only a few of its entries say that.
create index audit_event_retired on audit_event (object_id, sequence) where action in ('application.retired', 'application.reinstated');
