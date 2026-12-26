---
name: migration
description: Add or change database tables, columns, indexes, constraints or queries in Gopura. Use for every change of the schema or of the SQL behind the store.
argument-hint: "[what should change]"
---

# Change the database

Read `docs/data-model.md` and the database conventions in `docs/development.md` first.

1. **Look at the current state:** latest migrations, affected queries and their callers.
2. **Write a new migration.** Never edit a released one. Forward only.
3. **Protect the data in the database, not only in code:** foreign keys, `not null`, `check`, unique index for "only one active".
4. **Think of the running installation:**
   - Does it work with existing rows? Is there a default or a step that fills them?
   - Does it lock a large table? Split it, or build the index concurrently.
   - Removing or renaming takes two releases: first stop using, then remove.
5. **Rights:** the running role gets only what it needs. `audit_event` stays insert and read only.
6. **Queries:** write SQL, generate the code, use it only inside `internal/store`. Look at the query plan if the table can grow.
7. **Tests:**
   - from an empty database, and from the previous release with data in it
   - the constraint refuses the forbidden case
   - two transactions at the same time, where it matters
8. **Documentation:** update the table and the rules in `docs/data-model.md`.

Stop and ask if data could be lost, or if the update would take longer than a minute on a large installation.
