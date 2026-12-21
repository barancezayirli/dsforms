# The technical design

How an epic will be built, settled before its spec and tasks. One file per phase: `planning/designs/phase-N-<slug>.md`, written
in the plan step (`guides/epic.md` §0) after the research and the screens, and approved with the rest of the plan.

**Why:** every choice settled here is one the editing agent doesn't make. A task built from a settled design is built
right the first time; an open choice costs a stop for the owner, or a fix round later (`run-epic`).

## Before writing

- **Map the code**: one `auditor` on the release branch, for the modules, types, handlers and screens the epic will touch,
  as `name path:start-end`, and every place the code differs from what the plan assumes. This map is reused by
  `write-task`.
- Read `AGENTS.md` §3–§7, the research and the handoff.

## The file

```markdown
# <Epic>: technical design

Phase: <N> · Boards: <files> (<states>) · Research: <files> · Code map: auditor at <sha>, <date>
Every choice below is the owner's from <date> unless marked (default).

## 1. What changes, in one paragraph

## 2. Data model
Tables or types added or changed, with their fields, and the package that owns them; the schema change for a new database and for an existing one, and what happens to stored data.
What differs between self-hosted and hosted.

## 3. Modules
Per package: what it adds by exact name; the interfaces tasks will use; the routes and MCP tools that expose them, each with its access rule; and what moves.
The `AGENTS.md` rules each change follows. A change to one: the ADR it needs.

## 4. Behaviour at the edges
Errors, limits, timeouts, concurrency, what a person is told when refused, with the words: the rules that hold
across the epic (several screens, modules or tasks). One row each, `E1`, `E2`…, never renumbered; a task's Cases point
to them (`design E3`). A case of one task only is written in that task; `write-task` adds a row here when its cases
find one that tasks share, and shows it to the owner.

## 5. Risks
Each risk, how we'll know (a measurement, a test), and what we do if it happens.

## 6. Decisions
| Decision | Choice | Who |
|---|---|---|
| Where a freebie is stored | beside its form | (owner, <date>) |

## 7. Still open
Each with options and the lead's labelled pick. Nothing here may reach a task.
```

## Rules

- **Names, not prose, for interfaces.** Tasks copy them into Consumes / Produces.
- **A change to a rule of `AGENTS.md` §3–§7 gets an ADR** in `planning/decisions/`, with the owner's words, before the tasks.
- **Nothing still open reaches a task.** An open choice is settled here, or the task that needs it waits.
- **During the build**, a task that departs from the design writes an ADR on the feature branch with its reason, and
  the epic's report lists it under "decisions I made myself".
