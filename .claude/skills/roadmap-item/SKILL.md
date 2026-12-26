---
name: roadmap-item
description: Take an item of the Gopura roadmap from plan to finished. Use when asked to start, continue or finish a roadmap item or milestone, or to do "the next thing".
argument-hint: "[item, for example M1.3]"
---

# Work on a roadmap item

Item: `$ARGUMENTS`. If empty, take the first unchecked item in `ROADMAP.md`. Items are done in order. If an earlier one is open, say so before you skip it.

## 1. Understand

- Read the item, the goal of its milestone and its "Done when".
- Read the documents that `AGENTS.md` lists for the topic, and the code that exists.
- Check that `main` is current and the working tree is clean. If not, stop and ask.

## 2. Plan

Show a short plan:

- the result, as a user or operator will notice it
- the steps, each small enough for one pull request
- how "done" will be proven
- open decisions, each with your recommendation

If the documents already settle everything, continue without waiting. If a decision is open, wait for the answer.

## 3. Build

- Create a branch `type/short-description` from `main`.
- Start with the failing test for the most important rule.
- Use the matching skills: `migration`, `endpoint`, `screen`, `language`, `application`.
- Keep the application working after every step.

## 4. Prove

- Run the checks and all affected tests.
- Try the result as a user would: start the services, walk the path, look at the screen.
- Let the `reviewer` agent look at the change. Fix what it proves.
- Go through "Done when" point by point.

## 5. Finish

- Update the documents. New decision: add it to `docs/decisions.md` with the next number.
- Tick the item in `ROADMAP.md` only if every part of it is done. If something remains, write it as a new item instead.
- Report: what is ready, how it was checked, what is open, what comes next. Offer to commit.
