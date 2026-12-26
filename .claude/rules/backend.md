---
paths:
  - "**/*.go"
---

- Direction of imports: `docs/architecture.md#code-layout`. Conventions: `docs/development.md#backend-conventions`.
- Standard library first. Look into the installed Go version before writing a helper: it may exist by now.
- A handler decides nothing. A store function decides nothing. `internal/access` decides.
- Errors say what was attempted, without secrets or personal data. Compare with `errors.Is`, never by text.
- Every goroutine has an owner and an end.
- Comments explain why. No comment that repeats the code.
