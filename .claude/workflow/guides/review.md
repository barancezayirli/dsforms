# Review: what every reviewer shares

Read first by every `reviewer`. This file is what they have in common.

## The brief (the lead writes it)

The range and the head sha; the task's criteria; its `Consumes:` line (the review checks those boundaries too); the sibling tasks covering the same requirements; the findings
already recorded; the paths of this guide and `.claude/workflow/guides/testing.md`; the red-first record of the checkout that built
the branch (`git rev-parse --absolute-git-dir` there, then `/workflow-tdd.log`; in a parallel run, the task's
worktree); and a scratchpad folder. The lead commits first and checks `git status` after the reviewers return.

## Scope

- Review only the range the brief names (`git diff <base>...<head>`), plus the lines around it you need to judge it.
- Read `AGENTS.md` §2–§7 first, then the brief's task: its requirements and acceptance criteria are what
  the code must do.
- **Read-only.** No edits, no commits, no `git stash`, no checkout or `--detach` in the lead's working tree; read
  other commits with `git show <sha>:<path>` and `git diff`. To try something (run a
  test, change a line to see a test fail), make a throwaway worktree in the scratchpad folder the brief names,
  detached at the head commit, named after your aspect so parallel reviewers don't collide:
  `git worktree add --detach <scratchpad>/review-<aspect letter> <head sha>`; remove it when done
  (`git worktree remove`). Never run tests or delete files in the lead's checkout.

## Known findings and sibling tasks

The brief lists findings already recorded (outside the range, or raised by an earlier review) and the other tasks
that cover the same requirements. Don't report a known finding again, and don't report a requirement as untested
when a sibling task owns its proof.

## Owner decisions are fixed

The task's requirements and criteria, decisions tagged `(owner)`, the build plan and `AGENTS.md` are the
owner's. When a finding would change one of them ("this should also allow editing", "use a separate table"):
- report it under **Against an owner decision**, quoting the decision and where it was made;
- never grade it Critical or Important, and never phrase it as a fix.

The lead takes it to the owner.

## What to report

- Only real problems you can point at: a file and line, and a concrete case that goes wrong (an input, a sequence,
  a state). No style preferences the project's rules don't state.
- Report a finding only when you are confident it is real. If you are unsure, say what would settle it instead of
  guessing.
- Pre-existing problems outside the range: one line under **Outside the range**, never mixed with the findings.

## Report

Write it to the file the brief names as you go, then return it:

1. **Checked:** what you read and ran.
2. **Findings**, most severe first, each with an id (`<aspect letter><n>`, e.g. `T3`):
   - **Critical:** wrong behaviour, lost or exposed data, a criterion not met, a test that can't fail;
   - **Important:** a real defect with a narrower impact;
   - **Suggestion:** better, not wrong.

   Each: file:line, what goes wrong and when, and the fix if it is clear.
3. **Against an owner decision:** as above, or "none".
4. **Outside the range:** or "none".
