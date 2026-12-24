# The board

The maintainer's Kaneo project **Formward** (slug `FW`) shows **where everything stands**: one card per phase, with its tasks as subtasks (owner, 2026-12-24). It also holds the **requirements**: what the product must do and why. This repository holds everything about **how**: features, build plan, specs, tasks, decisions, progress. Read by `brainstorm` and `run-epic`.

| Thing | Where it lives |
|---|---|
| A phase | Kaneo: the card `Phase N · <name>`: what works when it is done, where it stands, what it needs from the owner |
| A phase's tasks | `planning/epics/`, with their criteria. On the board each is a subtask of the phase's card, `P<N>-T<n> · <title>`, with one or two plain sentences and its state, never a copy of the task |
| A requirement (`FW-4`) | Kaneo, in the owner's words: a subtask of the phase that builds it. One that its phase's tasks have replaced is archived and stays valid |
| Which phase builds it, and in what order | `planning/build-plan.md`, the row naming it |
| Specs, progress | `planning/` |
| Outside bug reports and requests | GitHub issues. One the owner takes on becomes an `FW` requirement |

**What never leaves the board for this public repository:** prices and business plans, how the hosted service is run, customers, and a security weakness that isn't fixed yet. A spec says "a plan has a limit on forms"; it never says what a plan costs.

## Tools

The Kaneo tools (`mcp__kaneo__*`), loaded with `ToolSearch`. Ask for this project's tasks only: a list of every project returns hundreds of thousands of characters. The project's id is not kept here; the maintainer's sessions have it in memory. Columns by slug: `to-do`, `in-progress`, `in-review`, `done`.

## Which requirement is next

The first phase of `planning/build-plan.md` that isn't ticked. With no build plan yet, that is what to plan first (`brainstorm`). A requirement whose text says it comes before or after another is kept in that order.

## When

| Moment | What |
|---|---|
| A phase's plan is approved | a subtask for each of its tasks, `to-do`, and one `Phase N: final checks, report and merge`. Requirements the tasks replace are archived, with a comment saying where they went on |
| A phase's first task starts | the phase's card to `in-progress` |
| A task starts, or is merged | its subtask to `in-progress`, or to `done` |
| The phase's report is written | the phase's card to `in-review` |
| The phase merges into the release branch | the card and its last subtask to `done`, with one comment: what was built and the report's path |
| A security weakness is mended, not released yet | its card to `in-review`; `done` only with the release |

A requirement that changed on the board since its spec was approved is a question for the owner, never a silent change to the plan. A Kaneo that can't be reached never stops a run: append `- <date> <HH:MM> board: <FW id> <change>` to the phase's record, and the next session that reaches it applies those lines in order.
