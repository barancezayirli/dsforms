# Reference research

The shape of a research file about how a reference product behaves, for an epic that must match it. Written by
`researcher` agents (one per area) into `planning/research/<epic>-<area>.md`; the lead writes the summary
`planning/research/<epic>.md`. Facts only: the owner decides.

Its expected values go straight into the tests, and its differences from the plan become the owner's questions.

## The brief

- The epic, and its numbered questions, each asking for "expected values a test can use".
- The earlier reference file, to cite rather than repeat (`planning/research/<product>-reference.md`, if there is one).
- The version to pin, and the sources the lead already knows (the docs repository, the installed app).
- The file to write, and this guide's path.

## The file

```markdown
# <Epic>: how <product> <version> behaves

Scope: <the epic and its features>. Adds to `<earlier reference>` (§…). Date. What was run, what was read.
The decisions are the owner's: where <product> differs from our plan, this file says so and doesn't pick.

## Source key
- [DOC] <docs repository> at <commit>
- [CODE] <bundle or repository> <version>, files read
- [RAN] scratch scripts: <names>, each a function lifted from [CODE] and run on cases
- [⚠] not verified

## Part 1 — <area>
<One paragraph: the rule, in plain words.>

| Input | Result | Why | Mark |
|---|---|---|---|
| `[[Note]]` with two notes named Note | the one in the same folder | resolver prefers the nearest path | [RAN] resolve.js |

## Expected values for tests
| ID | Given | Expect | Source | Test name |
|---|---|---|---|---|
| E1 | … | … | Part 1, row 3 | links_resolve_to_the_nearest_note |

## Differs from our plan
- D1 <what the plan or spec says> vs <what the product does>. Raises: <the question for the owner>.

## Corrections to <earlier reference>
- §… said …; the product does … [mark].

## Bearing on open questions
- Q3.4: <product> does option B [RAN]. (Which option matches; not which to take.)

## Not verified
- <claim> — what would settle it.
```

## Rules

- Every row carries its mark. A claim without one is `[⚠]`.
- Quote strings and patterns exactly; never paraphrase a regex.
- The product's code is read, never copied into ours.
- The lead's summary opens with "Where <product> differs from our plan". Each difference is a question for the owner,
  with options and the lead's labelled pick (`brainstorm`, How you talk).
