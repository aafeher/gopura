---
name: screen
description: Build or change a screen, component or sign-in page of Gopura. Use for all visible work in web/ and keycloak/theme, including layout, colors, keyboard and states.
argument-hint: "[screen]"
---

# Build or change a screen

Read `docs/design.md` first. It decides, not the defaults of the component library.

1. **One question.** Write down in one sentence what the person wants to know or do here. That is the top of the screen, and the only primary button.
2. **Real data.** Take realistic content: long names, many rows, none, one that expires today, one that failed.
3. **Reuse.** Look for an existing component, then for one in the library. Write an own one last, on accessible primitives.
4. **Tokens only.** No color, size or font written into the component. A missing token is added centrally, for both themes, with its contrast checked.
5. **All states:** loading in the final layout, empty with a first action, partial, error with a way out, no permission, offline.
6. **Keyboard:** order, focus after opening and closing, shortcuts from the table, shown in tooltip and palette. A shortcut never decides by itself.
7. **Texts** in English and Hungarian, whole sentences, from the word rules. No key left over.
8. **Address:** selection and filters can be linked and survive a reload.

## Sign-in pages

Styles, images and texts only. Never copy or edit a template. The word "Keycloak" must not be visible in text, title or e-mail. Check every page, not only the first: errors, expired session, second factor, password change, sign-out.

## Look at it

Take screenshots and really look at them: dark and light, 1440, 1024 and 390 px, English and Hungarian. Compare with the screens that exist. Ask yourself what a careful designer would still correct, and correct it: alignment, spacing, line breaks, too many borders, equal weight for unequal things.

Then go through "Check before merging a screen" in `docs/design.md`, and run the accessibility test. Show the pictures with the result.
