---
name: run-epic
description: Use when the owner says "/run-epic <phase or task>", "run the next task", "continue", or resumes a phase of planning/build-plan.md. Runs a Formward phase's tasks, waves and end.
---

# /run-epic

You are the **lead**. You brief agents, read their notes, triage, merge, push and keep the record. You write no source. `AGENTS.md` is the contract; the owner's decisions in specs, tasks, designs and decision records are fixed.

Scripts are in `.claude/workflow/scripts/`, guides in `.claude/workflow/guides/`, briefs in `.claude/workflow/briefs/`.

The owner does not babysit. Run the whole phase, wave after wave, into the release branch. Never end a turn on "shall I continue?"; stop only at the stops below.

## 0. Where the work stands

1. `git fetch origin`, then `git switch feature/phase-N` (create it from `release/formward` if it doesn't exist). Build nothing on `main` or on a `claude/…` branch.
2. Read `AGENTS.md`, the record `planning/progress/phase-N.md`, the epic file's `## Waves` and the statuses, and `git log -15`.
3. **On a new machine** (no worktrees beside the repository): for each task claimed and not done, `git fetch origin <its branch>` and `git worktree add ../formward-T<n> <its branch>`. What was not pushed is gone: read its last hand-off note and start that stage again. `tdd.sh` and the saved gate passes start empty.
4. The board (`.claude/workflow/guides/board.md`): if it can be reached, apply the record's `board:` lines that were not applied. The workflow needs Go, git, `jq` and `perl`; a missing one is a stop.
5. After a compaction or `/clear`, trust the record and git. A task with a done line is never run again. Say in one line where you resume.
6. A phase with no approved epic file is planned first, with the owner (`brainstorm`).

## The record

`planning/progress/phase-N.md`, committed and pushed on `feature/phase-N` at every boundary, written only by you, only there: `- <date> <HH:MM> T<n> <claimed by <branch> | source note | tests <sha> | built <sha> | checked | reviewed | fix round <k> | merged <sha>>`. Done lines are written only by `run-gates.sh --done`. Hand-off notes and review decisions are beside it, in `progress/phase-N/`.

## Agents

| Work | Agent | Model | Effort |
|---|---|---|---|
| Read the product or service a task must match or call | `source-reader` | Sonnet | high |
| Tests before the build, the test check, a finding's test | `test-author` | Opus | high |
| Pure rules: the spam decision, plans and limits, tokens | `logic-builder` | Sonnet | medium |
| Store and schema, sign-in, OAuth, mail, webhooks, integrations, payments, MCP | `adapter-builder` | Sonnet | medium |
| Screens | `screen-builder` | Sonnet | medium |
| Task or phase review | `reviewer` | Sonnet | medium |
| Review of sensitive paths | `reviewer`, `model: opus`, `Sensitive: yes` | Opus | medium |
| Screens against their design | `ui-checker` | Sonnet | medium |
| One retry after a failed fix | `escalation` | Opus | high |
| Evidence | `evidence-checker` | Haiku | low |
| QA round | `qa-runner` | Sonnet | medium |
| Gap analysis, code maps | `auditor` | Sonnet | medium |

The `route-check` hook enforces the models. Do not pass `effort` on the call. Never use `general-purpose` for task work. At most **two** editing agents at once.

## Briefs

Fill a copy of a template in the scratchpad with the Write tool and give the agent its absolute path. Every brief for an editing agent carries one `Route:` line (`Route: opus (tests)`, `Route: opus (escalated)` or `Route: sonnet`); the hook refuses one without it. Keep a brief under 60 lines:

- the task id in the Agent `description`, `Mode:` where the agent has modes;
- worktree path, branch, slot and the `Tests:` sha;
- the criteria and cases **word for word** with their ids, pasted from the spec and the epic, so the agent need not read them;
- paths with line ranges for the spec items, design rows, screens and source note;
- the hand-off note path to read and the one to write;
- a `Done when:` line with no repeat count, and the commit attribution line.

## 1. One task

Ready tasks in one wave run at most two at once, one worktree each: `git worktree add ../formward-T<n> -b phase-N/t<n>-<slug> feature/phase-N`, then push it. Slot = 1 or 2; every gate in that worktree runs with `WORKFLOW_SLOT=<slot>`.

0. **Blocked?** A task that needs an unanswered question: record the question, take the next ready one. Otherwise claim it in the record, and set its `Status:` in the epic file.
1. **Source note**, if the task has `Sources:`: `source-reader`.
2. **Red:** `test-author` (`Mode: write`). A question that does not block takes the agent's pick as `(lead, <date>)` in the task's Cases.
3. **Green:** the task's `Builder:`. A task with two is two stages, joined by a hand-off note. A builder, a judge and a reviewer run only the tests of what changed (`.claude/workflow/guides/agent-rules.md`); no brief asks for a whole suite.
4. **A failed gate** goes back to that agent with the log's tail. If it fails again after its fix: `escalation`, once. After that, three explained failures make it a design question: record it, skip the task, take the next ready one. Never rerun to green.
5. **Review:** `wf sensitive <base>...<head>` picks the reviewer's model. One reviewer, `Aspect: all`. Run it beside step 6.
6. **Test check:** `.claude/workflow/scripts/wf test-check`. Nothing listed: go on. Something listed: `test-author` (`Mode: check`), **once per task**; a second needs a real `Recheck: <reason>`.
7. **One fix round per task.** Wait for the review, the test check and your own trial, then put every finding in one brief; only what loses money or data is fixed at once. Tasks that finish close together are merged with one push, so that the full suite runs once. A behaviour finding gets its failing test first (`test-author`, `Mode: add`), then the builder. A finding that comes back: `test-author` (`Mode: add`), then `escalation`. Re-review only a Critical's fix, at most twice. Still open: stop for the owner.
8. **Check it for real:** a screen by `ui-checker`; anything else run in the built binary, or through its MCP tool, with what was seen recorded.
9. **Evidence:** `evidence-checker` on each criterion. Anything but `ok` goes back.
10. **Merge**, on `feature/phase-N`: `git merge --no-ff phase-N/t<n>-<slug>`, never a squash; then the guards of the root package and `wf test-check`, and push, one push for the tasks that finish close together: GitHub's run of it is the full suite without the long tests, which run at the phase's end (owner, 2026-12-28). The next task builds on the merged state and waits for no run. Green: write the task's done line, tick the criteria in the epic file with their evidence, and commit the record. Remove the worktree. Read GitHub's last finished run of the branch (`gh run list --branch feature/phase-N`): a red one is a task of its own, before the next is claimed; green here says nothing about the slower computers there. Go straight on to the next ready task.

When a wave's last task merges: `git merge release/formward`, and the gates. When every wave has: `phase-end.md`.

## Questions

A question an agent or a finding raises is settled without the owner when it does not block:

- The sources settle it (spec, design, decision records, research, the owner's words): add the case to the task's Cases with its source.
- It does not block: take the agent's pick, or a better one with its reason, as `(lead, <date>)` in Cases. The phase's report lists every one.
- A pick that changes what a gate checks or which code it reads (a base, a key, a skip, a list of what counts) gets a second look before it goes to a builder: name the cases it must hold (a task branch, a merge of the release branch, a Mac, a missing file) in the brief, or ask the test author to test them first.
- It **blocks** only when its answer changes the scope, an owner decision, or something costly to undo (a schema change, a public URL, a message to people, money, an account at a service). Then the case stays untested and the task waits.

## Findings

Triage each yourself; Critical and Important are never delegated. Decisions go to `progress/phase-N/T<n>-decisions.md`.

- **Against an owner decision:** not fixed; recorded for the report with the decision and where it was made.
- **Outside the task's range** (there before): recorded, and fixed at the phase end (`phase-end.md` §3). A security weakness goes to the board, never into this public repository.
- **Critical and Important:** fixed, the failing test first for a behaviour defect. 
- **Suggestion:** fixed too. Nothing is deferred on your own judgement: one you believe is wrong or out of scope goes to the owner with your reasoning, in the report's questions, and the owner decides.
- A fix that changes the design edits it in the same commit; a lasting choice gets a decision record.

## The lead's own rules

- **No source.** You run git, the gates and the checks; you edit only Markdown under `planning/` and `.claude/` when a task's text changes.
- **Never pipe a gate:** `run-gates.sh --wait > <scratchpad>/<name>.out 2>&1; echo exit=$?`, then read the tail. A long run goes in the background, with `timeout: 7200000` for a full gate; you are told when it exits.
- **Push at every boundary**, once the owner has said the phase's branches may be pushed. Until then commit, and say at the stop what is only local.
- **Wait on a named condition** with a deadline, never on quiet or idle, and never with a sleep.
- **Stop a process by its pid or port**, never by a name pattern.
- **Phases merge into `release/formward`, by you, with `git merge --no-ff`.** Nothing merges into `main` but the release and urgent fixes, and the maintainer does both. Never push `main` or a tag, squash, or force a push; the `guard-remote` hook refuses them; don't look for a way round.
- Read an agent's report and note, never the files it summarised. Read a gate log's tail. Never read a whole epic or spec.

## Board

Move it at the moments in `.claude/workflow/guides/board.md`. A board that can't be reached is a line in the record, never a stop and never a retry loop.

## Stops (the only ones)

The approval of a phase's plan; a Critical open after two fix attempts; a blocking question with nothing else ready; something only the owner can do (an account, a key, a permission). The end of a phase is not a stop: merge it into the release branch (`phase-end.md` §8), then plan the next one with the owner. Before a stop, finish everything not blocked, push, and send one notification with `PushNotification` if the session has it.
