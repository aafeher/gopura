---
paths:
  - "web/**"
---

- Look and behavior: `docs/design.md`. Conventions: `docs/development.md#interface-conventions`.
- The component library adapts to our tokens, not the other way round. Change its theme centrally.
- Icon names must be complete in the source, never put together, otherwise they are not bundled and the policy blocks them.
- Plurals through our own helper with CLDR categories, not through the pipe syntax of the translation library.
- `start` and `end` instead of `left` and `right`.
- Never `v-html`.
- Check the installed version of the library in `node_modules` before using a property. Examples from memory are often for an older major version.
