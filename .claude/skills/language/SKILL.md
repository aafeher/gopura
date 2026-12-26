---
name: language
description: Add a new language to Gopura, or complete and correct an existing translation, including sign-in pages and e-mails.
argument-hint: "[language tag, for example de]"
---

# Add or complete a language

Read `docs/i18n.md` first. Language: `$ARGUMENTS`

1. **Tone and words.** Decide on formal or informal address and on a short glossary: access, request, approval, role, review, expiry, sign in. Propose it before translating everything. Add the row to the tone table.
2. **Check the sources we build on:** does the component library have this language, and are the texts of the sign-in engine complete in the pinned version? List what is missing.
3. **Translate** interface, errors and e-mails from English. Whole sentences, natural wording, not word by word. Compare with Hungarian where the meaning is unclear.
4. **Plurals:** give exactly the CLDR categories this language uses.
5. **Sign-in pages:** add only the missing or changed texts.
6. **Register** the language in the interface, in the sign-in engine and in the e-mails, under its own name ("Deutsch", not "German").
7. **Check:** no missing or unused key, same placeholders as in English, correct dates, numbers and sorting.
8. **Look** at the main path in this language, in both themes and at 390 px. Fix the layout, not the language, if a text does not fit.

A translation you made is a draft until a fluent speaker has confirmed it. Say so in the report, and do not mark the language as released before that.
