---
name: write-task
description: Use when the owner says "write it" for a task or an epic, when an approved build plan or spec needs its tasks written, or when a task needs a change.
---

# Write a task or an epic

A task is one piece of work an agent can build and a tester can check: a vertical slice, cut by what a person can
test, never by technical layer ("the migration", "the API", "the screen" are not tasks). A phase is an epic: a group of
tasks, ending in a gap analysis and a full review.

**You write only what the owner decided, and you never copy it.** Requirements, criteria and decisions live in the
spec and the technical design; a task names them by ID. What a task adds is its **Cases**: what each covered item
does in each case, decided before approval. A task that comes from no spec (a small addition to an existing project)
carries its own criteria, agreed in brainstorm. If something needed is still open, ask; never fill it in.

## Where

`planning/epics/phase-N-<slug>.md`, every task of a phase in one file: it is the index, and `wf trace` reads it. The board shows each task as a subtask of its phase, without its criteria (`.claude/workflow/guides/board.md`). Task ids are `T<n>`, numbered across the repository, continuing the build plan's. A standalone task is `planning/tasks/T<n>-<slug>.md` in the same format.

## The task

```markdown
### T3 · <Area>: <what a person can now do>
Status: todo
Covers: NOTE-R2, NOTE-AC2, NOTE-AC3
Depends on: T1                      (or "none")
Touches: internal/store, templates/base.html, main.go   (packages and shared hotspots it changes)
Builder: logic-builder              (or screen-builder, adapter-builder; a task that needs two names both, in order)
Sources: research/phase-3-formspree.md §3   (only when it ports behaviour)
Handoff: forms.list.1–2   (only when it builds a screen)

#### Why
<One or two lines: the problem as a person observes it. Spec: specs/<slug>.md>

#### Rules
- <a task-level rule the owner agreed that no spec or design holds; usually there is none>

#### Interfaces
Consumes: <what it uses from other tasks, by exact name: `store.FindForms(q string) ([]Form, error)` (T1)>
Produces: <what other tasks will use from it, by exact name, or "nothing">

#### Cases
- NOTE-R2: an empty search → no query; the list stays as it was (default)
- NOTE-AC2: a search for "cat?" → the same forms as "cat" (owner, <date>)
- NOTE-AC2: the database doesn't answer → design E3
- NOTE-AC3: QA: open forms.list.2 in the running app

#### Criteria
- [ ] NOTE-AC2
- [ ] NOTE-AC3
```

A standalone task with no spec writes its criteria in full, with IDs from the task ID (`- [ ] T9-AC1 <the
criterion>`), and lists them under `Covers:`. With no spec, the task is their only home.

## Rules

1. **Covers names every requirement and criterion the task delivers.** Together, a phase's tasks cover every
   criterion the phase owns. `wf trace` checks it.
2. **Name, never copy.** A requirement, criterion or decision is written once, in the spec or the design, and the
   task names it (`NOTE-AC2`, `design E3`). The brief pastes it from there (`run-epic` → Briefs). If a criterion is too big for one task, ask the owner whether to split it in the spec.
3. **Every covered item has its cases**, each with one outcome and its source: `(owner, <date>)`, a pointer, or
   `(default)` for the owner to confirm at step 4. A case of more than one task is a design §4 row each task points
   to. One decided during the run is `(lead, <date>)` (`run-epic/SKILL.md` §1).
4. **Depends on is real.** A task depends on another only when it consumes something that task produces. Don't add one "to be safe".
5. **Interfaces are exact names.** Parallel worktrees can't see each other's code. Consumes / Produces is how they
   stay compatible, so write the real names and shapes, from the interfaces the code already declares where they exist.
6. **No code references** in Why, Rules or Cases: no file, table or function names. Interfaces is
   the one place for names.
7. **Size.** One task is a few hours to a day of agent work: one behaviour end to end, with its tests. If the
   criteria list passes about eight, or the task touches more than one package's core rules, split it.
8. **Touches is what the task changes**, from the code map: packages by path, and every shared hotspot by name
   (`main.go`, the schema, `static/app.css`, a shared template, `go.mod`, the page lists of `AGENTS.md` §6). It decides
   which tasks can run together (Waves).
9. **Handoff names the file and states** a screen task builds (`guides/ui.md`). A screen task without one isn't
   ready: the handoff comes first.

## The epic file

```markdown
# Phase 3 — <name>
Status: planned
Spec: specs/<slug>.md · Design: designs/phase-3-<slug>.md · Handoff: <boards, or "none">
Done when: <what the owner can see or run at the end>

## Background
<Why this group of work, and what is true when it's done.>

## Waves
- W1: T31
- W2: T32 ∥ T33      (T33 owns the table header; T32 adds its panel beside it)
- W3: T34

### T31 · <title>
...
```

**Waves** come from Depends on: a task's wave is one after the latest wave it depends on. Two tasks in one wave whose
Touches overlap either each get an `Owns:` line (which part of the shared file is whose), or one gets
`Serial with: T<n>` and waits for it. `Owns:` splits a file, not behaviour: two tasks adding states or events to one
state machine are `Serial with:`, and the later one's Cases hold the cross cases (`run-epic/SKILL.md`).
`wf trace` checks the waves against Depends on; the overlaps are yours to check.

## Steps

1. Gather the approved spec (or the brainstorm notes for a standalone task), the build plan's lines for these tasks,
   and `AGENTS.md` §3.
2. **Map the code** (skip it while there is no code yet, and reuse the technical design's map when the release branch hasn't
   moved since): one `auditor`, once for the batch, on the release branch at
   the current commit. Ask for the modules, types, handlers and screens the batch's tasks will touch or build on,
   as `name path:start-end`, and for every place the code differs from what the plan or spec assumes (a name, a
   shape, something already built, something missing). Use its names in each task's Interfaces.
3. Draft every task of the batch (one phase, one epic or one task), with Touches from the map, and the epic's Waves.
   Then **its cases**: one `test-author` per task, in one message (`Mode: cases`, `Route: opus
   (tests)`), with the drafted task, its spec items word for word and the design's path. It
   returns the cases with outcomes and sources, and the open ones with options and its pick. Write them into Cases;
   a case two tasks share becomes a design §4 row.
4. **Show the full drafts** to the owner, in a phase together with its design and spec as one plan, with anything you had to choose marked `(default)`, and below them:
   - **Where the code differs from the plan**: each difference from the map, with its options and your labelled
     pick. An answer goes into the tasks it affects, or into the spec (`write-spec`) if it changes behaviour.
   - **The route of each task**, from the agent table in `run-epic`.
   - **The waves**, and each overlap's Owns or Serial with.
   - **The open cases**, each with its options and your labelled pick, and the design rows you added. An answer goes
     into Cases, or the design when shared. No task is approved with a case open.

   Approval covers only what the owner has seen.
5. Make the owner's changes. Repeat until approved.
6. Write the epic file.
7. Run the trace and fix any gap (or ask the owner whether the item is out of scope):

   ```
   .claude/workflow/scripts/wf trace --upto tasks --phase <N>
   ```

   It also checks the Waves, and a case for every covered ID in each task file with Cases.

8. Commit the epic file.
