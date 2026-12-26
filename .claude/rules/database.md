---
paths:
  - "migrations/**"
  - "internal/store/**"
---

- Use the `migration` skill for every change of the schema.
- Released migrations are never edited.
- Generated files are never edited by hand.
- `audit_event`: insert and read only, also in tests and tools.
