# The board

The maintainer's Kaneo project **Formward** (slug `FW`) holds the **requirements**: what the product must do and why. This repository holds everything about **how**: features, build plan, specs, tasks, decisions, progress. Read by `brainstorm` and `run-epic`.

| Thing | Where it lives |
|---|---|
| A requirement (`FW-4`) | Kaneo, in the owner's words |
| Which phase builds it, and in what order | `planning/build-plan.md`, the row naming it |
| Specs, tasks, progress | `planning/`; tasks are not copied to the board |
| Outside bug reports and requests | GitHub issues. One the owner takes on becomes an `FW` requirement |

**What never leaves the board for this public repository:** prices and business plans, how the hosted service is run, customers, and a security weakness that isn't fixed yet. A spec says "a plan has a limit on forms"; it never says what a plan costs.

## Tools

The Kaneo tools (`mcp__kaneo__*`), loaded with `ToolSearch`. Ask for this project's tasks only: a list of every project returns hundreds of thousands of characters. The project's id is not kept here; the maintainer's sessions have it in memory. Columns by slug: `to-do`, `in-progress`, `in-review`, `done`.

## Which requirement is next

The first phase of `planning/build-plan.md` that isn't ticked. With no build plan yet, that is what to plan first (`brainstorm`). A requirement whose text says it comes before or after another is kept in that order.

## When

| Moment | What |
|---|---|
| A phase's planning starts | its requirements to `in-progress` |
| The phase's report is written | to `in-review` |
| The phase merges into the release branch | to `done` when nothing of the requirement is left for a later phase, with one comment: what was built and the report's path |

A requirement that changed on the board since its spec was approved is a question for the owner, never a silent change to the plan. A Kaneo that can't be reached never stops a run: append `- <date> <HH:MM> board: <FW id> <change>` to the phase's record, and the next session that reaches it applies those lines in order.
