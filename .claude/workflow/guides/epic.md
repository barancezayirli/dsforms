# The phase

How a phase of `planning/build-plan.md` goes from its line there to the release branch. Read by `brainstorm`, `write-task` and `run-epic`. A phase is an epic: one epic file, one branch `feature/phase-N`.

    main ─────────── urgent fixes only ──────────● the release
      └── release/formward ──●────────●────────●─┘
                          phase 0  phase 1  phase 2

All work happens on the release branch. Nothing reaches users until the owner merges it to `main`, once, when everything is ready (`release`).

| Step | What happens | Who |
|---|---|---|
| 0. Plan | one plan: research, screens, technical design, spec, tasks | owner and Claude: **the owner approves once** |
| 1. Build | the tasks, wave by wave, each merged into the feature branch | unattended |
| 2. Finish | gap analysis, one full review, fixes, full gates, QA, the report | unattended |
| 3. Merge | the phase into `release/formward` | the lead |

## 0. Plan

Keep phases small: a phase that can't be described in one "Done when" line is two.

1. **Start** `feature/phase-N` from `release/formward`. Its card on the board goes to `in-progress` (`board.md`).
2. **Research** what the requirements leave open, and ask the owner only what the sources can't settle, one question at a time (`brainstorm`). Written to `planning/research/phase-N-<slug>.md` when it feeds the plan. An unknown only a measurement settles is a spike (`spike.md`), when the owner says yes.
3. **Screens first, when the phase has new ones.** They are shown and approved on their own before the rest is written (`ui.md`): a screen is the costliest thing to redo.
4. **Draft the rest as one plan**, each file marked `Status: Draft`:
   - the technical design, `planning/designs/phase-N-<slug>.md` (`technical-design.md`);
   - the spec, `planning/specs/<slug>.md` (`write-spec`);
   - the tasks with their Cases and Waves, `planning/epics/phase-N-<slug>.md` (`write-task`).
5. **Show the whole plan** in one message: what will be built, the choices marked `(default)`, the open questions with your picks, the tasks. **One "write it" approves it.** Each file's status becomes `Approved (owner, <date>)`, and it is committed.

Drafts may be written on the feature branch so the owner can read them in full. No test and no code is written before the approval.

## 1. Build

- **Waves.** A task starts as soon as every task it depends on has merged into the feature branch. At most two builders at once.
- **One worktree per running task**, `../formward-T<n>`, on `phase-N/t<n>-<slug>`, with one editing agent and its own slot.
- **Merge, never rebase or squash.** A task branch takes newer commits with `git merge`; done, it merges into the feature branch with `--no-ff`. A squash would drop the `Tests:` and `Test accepted:` lines `wf test-check` reads.
- **Everything is pushed as it happens**, once the owner has said this branch may be pushed.
- **When a wave's last task merges**, `release/formward` is merged into the feature branch, so drift shows early.

## 2 and 3. Finish and merge

`.claude/skills/run-epic/phase-end.md`, over `release/formward...feature/phase-N`. A phase merges only when no fix is open.

## Urgent fixes

A bug that hurts today's users doesn't wait for the release: `fix/<slug>` from `main`, tests first, the gates, and a draft pull request to `main` that the maintainer merges (that merge publishes a version). Then merge `main` into `release/formward`.
