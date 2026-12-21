---
name: write-spec
description: Use when the owner says "write it" for a spec, when brainstorm reaches the build plan and a feature needs its spec, or when an approved spec needs a change.
---

# Write a spec

A spec says what the product must do, for whom, and how anyone can tell it does it: behaviour, inputs and outputs,
in plain language. It never says how it is built. Tasks are cut from it (`write-task`), and every acceptance
criterion becomes a test.

**You write only what the owner decided.** Something still open goes under Open questions; it is never filled in
with a sensible guess. A default you had to choose to make the spec readable is written as a decision tagged
`(default)`, and you list it for the owner when you show the draft.

## Where

`planning/specs/<slug>.md`, one file per feature area of a phase, as agreed with the owner in brainstorm. Ask if it
wasn't agreed.

## The format

```markdown
# <Area> — <Feature> — Product Spec

**ID:** NOTE
**Phase:** 3
**Status:** Draft. **Scope:** <one sentence>. Defines desired behaviour, not implementation.
**Related:** <the pages or files a reader needs, or "none">

## 1. Purpose

<What is wrong or missing today, who it hurts, and what changes. A short paragraph.>

## 2. Scope

### 2.1 In scope
- <one line each>

### 2.2 Out of scope
- <one line each: what a reader might expect and won't get>

## 3. Definitions
- **<Term>:** <one sentence>.

## 4. Requirements
- **R1.** <one rule the product must follow>. (F2)
- **R2.** ... (F2, F5)

## 5. Acceptance criteria
- **AC1.** <what a tester does and what they see>. (R1)
- **AC2.** ... (R1, R2)

## 6. Decisions
- **D1.** <the choice>, because <the reason>. (owner, <date>)
- **D2.** <the choice>, because <the reason>. (default)

## 7. Open questions
- **Q1.** <the question>. Options: <a>, <b>. My pick: <a> — <reason>. Blocks: <R or AC ids, or "nothing yet">.
```

## Rules

1. **The ID** is a short code in capitals (`NOTE`, `PAY`), and **Phase** the phase that builds the spec. Elsewhere, requirements and criteria are named with it:
   `NOTE-R1`, `NOTE-AC3`. Tasks cover them by these names and tests carry them.
2. **Numbers are never reused or changed** once the owner approves the spec. A new requirement gets the next number.
   A dropped one stays, marked `[out of scope] (owner, <date>)`.
3. **Each requirement names the features it comes from** (`(F2)`, from `planning/features.md`). Each acceptance
   criterion names the requirements it proves (`(R1)`). The parentheses go at the end of the item, after its
   sentence.
4. **Behaviour only.** No file, class, table, column, config key or function names. Say what a person observes.
5. **Each acceptance criterion is checkable on its own.** A tester does one thing and sees one outcome. If it needs
   "and" to describe two outcomes, split it.
6. **Each acceptance criterion can become a test.** If you can't say what would make it fail, it is too vague.
7. **Say where self-hosted and hosted differ**, or that they don't. A self-hosted install gets every feature and never sees
   plans, billing or organizations. Never a price or a limit's number: those are settings, and this file is public.
8. **Decisions say who made them**: `(owner, <date>)` or `(default)`. Agents and reviewers treat owner decisions as
   fixed.
9. **The words are the owner's.** When the owner said how something should behave, use their wording.
10. **Each handoff state the spec's screens build is a criterion**, named by its number: `AC7. forms.list.2 with
   no matches says so and offers to clear the filter. (R3)` (`.claude/workflow/guides/ui.md`). That's how the trace reaches it.

## Steps

1. Gather what was decided: the brainstorm notes, `planning/features.md`, the owner's answers. Read the code only to
   check that a claim about today's behaviour is true.
2. Draft the whole spec.
3. **Show the full draft** to the owner, and below it:
   - the `(default)` decisions, for the owner to confirm or change;
   - the open questions.

   Approval covers only what the owner has seen. "Looks good" about an idea is not approval of a spec they haven't
   read.
4. Make the owner's changes. Repeat until the owner approves.
5. In a phase's plan the spec is shown and approved together with the design and the tasks (`guides/epic.md` §0).
   Save it with **Status: Approved (owner, <date>)**, run the trace, and fix any gap it shows (or ask the
   owner whether the item is out of scope):

   ```
   .claude/workflow/scripts/wf trace --upto spec --phase <N>
   ```

6. Commit the spec on its own.

## Changing an approved spec

The same steps, showing only the change. Never renumber. If a task or test already covers an item that changes,
say which, so its task can be updated.
