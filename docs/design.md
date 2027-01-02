# Design

A calm, precise tool. Dark graphite or clean light surfaces, one teal accent, thin lines instead of shadows, numbers that line up. Every screen answers one question first: _what do I have to do?_

## Principles

1. **The next action is obvious.** One primary button per screen.
2. **Show, then ask.** Useful content first, forms on demand.
3. **Color means something.** Teal is action and selection. Amber, red and green are states, always with an icon or a word.
4. **Dense, not crowded.** Many rows on a screen, steady spacing, no decoration without information.
5. **Nothing jumps.** Parts appear as they arrive, in the place reserved for them.
6. **The keyboard is a first-class way to work,** never the only one.

## Tokens

Defined once as CSS variables. Components use names, never color values.

| Token          | Dark      | Light     | Use                                          |
| -------------- | --------- | --------- | -------------------------------------------- |
| `canvas`       | `#0A0C0F` | `#F4F6F8` | Page                                         |
| `rail`         | `#0D1013` | `#EEF1F4` | Navigation, side lists                       |
| `surface`      | `#111418` | `#FFFFFF` | Cards, panels                                |
| `raised`       | `#161A20` | `#E6EAEE` | Tiles, selected rows, chips                  |
| `raised-hover` | `#1D232B` | `#ECEFF3` | Hover                                        |
| `field`        | `#0D1013` | `#FFFFFF` | Form fields                                  |
| `line`         | `#222831` | `#DDE2E8` | Card borders, dividers                       |
| `line-strong`  | `#2A313B` | `#CFD6DE` | Emphasized borders                           |
| `line-control` | `#5F666F` | `#888F97` | Borders of form fields                       |
| `fg`           | `#E7EBF0` | `#0F172A` | Text                                         |
| `fg-secondary` | `#C6CDD6` | `#334155` | Secondary text                               |
| `muted`        | `#A9B2BE` | `#475569` | Labels                                       |
| `subtle`       | `#8C96A4` | `#5B6675` | Captions, IDs                                |
| `faint`        | `#798391` | `#68727F` | Placeholders, on `surface` and `canvas` only |
| `accent`       | `#2DD4BF` | `#0F766E` | Primary action, selection, focus             |
| `accent-hover` | `#5EEAD4` | `#115E59` | Hover on accent                              |
| `on-accent`    | `#0A0C0F` | `#FFFFFF` | Text on accent                               |
| `success`      | `#4ADE80` | `#14793A` | Active, approved                             |
| `warning`      | `#FBBF24` | `#AB4F09` | Waiting, expires soon                        |
| `danger`       | `#F87171` | `#CC2323` | Rejected, failed, destructive                |
| `info`         | `#38BDF8` | `#0369A1` | Neutral notice                               |

Text colors reach 4.5:1 and field borders 3:1 on the backgrounds they are used on. A test keeps it that way.

|         | Value                                                                               |
| ------- | ----------------------------------------------------------------------------------- |
| Fonts   | Inter for text, JetBrains Mono for numbers, dates, IDs and shortcuts. Both bundled. |
| Sizes   | 11, 12, 13, **14**, 16, 18, 22, 26 px. Line height 1.4.                             |
| Corners | 3 px chips, 4 px controls, 6 px cards                                               |
| Spacing | Multiples of 4 px                                                                   |
| Targets | 40 px buttons and fields, 44 px navigation and touch                                |
| Shadows | Only for dialogs and menus                                                          |
| Motion  | 75–160 ms, opacity only. None if the system asks for reduced motion.                |
| Icons   | Lucide, 16 and 20 px, 1.75 px line. Bundled.                                        |

## Layout

- **Navigation rail,** 64 px, icons with labels on hover and focus, badge for open approvals. Theme and account at the bottom.
- **List and detail** side by side for approvals, people, applications and reviews. The address contains the selection and the search, so both can be linked. They stay in the history of the browser.
- **Below 1024 px** list and detail become two steps. **Below 720 px** the rail becomes a bottom bar with at most five entries, and the page scrolls as one. The search, the settings and the pages for administrators and auditors are in the menu of the account there, and the theme is in the settings.
- **Settings** are one page with a sticky section index.
- **Who is not signed in** goes straight to the sign-in page and then returns to the page they wanted. Signed out, session ended and failed sign-in are pages of their own, without the navigation.
- Content width at most 1280 px, forms at most 640 px.

## Screens

| Screen               | First thing to see                                                                                    |
| -------------------- | ----------------------------------------------------------------------------------------------------- |
| Home                 | What waits for me, what expires soon, what I have                                                     |
| Request              | Catalog with search. The form opens beside it.                                                        |
| My access            | Each role with a bar for the remaining time                                                           |
| Approvals            | Oldest first: who, what, why, until when, and any conflict                                            |
| Reviews              | Progress, then row by row: keep or remove. Only to remove asks first.                                 |
| People, Applications | List and detail. Every right with its source and approver.                                            |
| Tasks                | What is to be done by hand in an application, oldest first                                            |
| Audit log            | Timeline with filters, detail beside it                                                               |
| Access report        | Who had access on the chosen day, by application. Also on paper.                                      |
| Status               | Whether the installation has a problem, then what helps                                               |
| Settings             | My profile, sign-in security, deputy, language, theme                                                 |
| Sign-in              | Split screen: short introduction on the left, form on the right. Same tokens and fonts as the portal. |

**Characteristic element:** wherever an access appears, a thin bar shows its life: granted, now, end. Teal, amber in the last 14 days, gray after the end. It appears the same way in lists, details, approvals and reports.

## Components

[Nuxt UI](https://ui.nuxt.com/) for Vue is the base, with our tokens as its theme. Its defaults are adjusted centrally, not per screen. An own component is written only if the library has none, and it is built on the same accessible primitives.

Each of them is defined once: status badge, person, role, access bar, KPI tile, filter bar, empty state, confirmation.

## States

Every view has all of these: loading (skeleton in the final layout), empty (what this is, and the first action), partial, error (what happened, what to do, retry), no permission, offline.

- **Actions** confirm in place. A message appears only if the result is not visible.
- **Destructive or far-reaching actions** ask with a dialog that names the object and the consequence. The button says what it does: "End access", never "OK".
- **Forms** ask before something that was entered is lost: when the page is left, at sign-out, and when the browser closes it.
- **First start** shows a checklist inside the page, not a wizard.
- **Settings** of a person apply right away. Settings of the installation need "Save".

## Keyboard

| Keys                             | Action                                                                            |
| -------------------------------- | --------------------------------------------------------------------------------- |
| `Ctrl K` / `⌘ K`                 | Command palette: go anywhere, find people, applications and requests, run actions |
| `?`                              | List of shortcuts for this screen                                                 |
| `/`                              | Search on this screen                                                             |
| `G` then `H` `R` `M` `A` `V` `T` | Go to home, request, my access, approvals, reviews, tasks                         |
| `↑` `↓` or `J` `K`               | Move in a list                                                                    |
| `Enter`, `Esc`                   | Open, close or go back                                                            |
| `X`, `Shift X`                   | Select a row, select a range                                                      |
| `A`, `R`                         | Open approve or reject for the selected request. **Never decides by itself.**     |
| `Ctrl Enter` / `⌘ Enter`         | Submit the form                                                                   |

- Shortcuts are shown in tooltips and in the palette.
- If a critical role needs a new sign-in first, `A` leads there, like the button in its place.
- Single-key shortcuts never fire while typing, and can be switched off in the settings (WCAG 2.1.4).
- They follow the letter printed on the key. Greek and Cyrillic keys count by their position.
- They must not collide with the browser or with screen readers.

## Accessibility

WCAG 2.2 AA is part of "done", not a later phase.

- Everything works with the keyboard alone, in a logical order, with a visible 2 px focus ring.
- Focus moves into a dialog and returns to where it came from.
- Real elements before ARIA. Lists, tables and headings are what they look like.
- Changes that happen by themselves are announced.
- Usable at 200% zoom and at a width of 320 px.

## Words

Sentence case. Verbs on buttons. No jargon: "sign in", not "authenticate"; "access", not "entitlement". Keycloak, OIDC and SAML appear only where administrators configure them. Error texts say what to do next and never blame.

## Check before merging a screen

- [ ] Dark and light
- [ ] 1440, 1024 and 390 px wide
- [ ] English and Hungarian, and a text 40% longer
- [ ] Keyboard only, from start to finish
- [ ] All states above
- [ ] No violation reported by the accessibility test
