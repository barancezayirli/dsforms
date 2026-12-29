# The end of a phase

Runs when every task is merged into `feature/phase-N`, unattended, in this order, over `release/formward...feature/phase-N`. It stops only where `SKILL.md` says. Record after each section.

## 0. The release branch first

If `release/formward` moved, merge it in (never a rebase), so every check below sees what will land. Record the sha.

## 1. Trace

`.claude/workflow/scripts/wf trace --phase N`. A criterion no test carries is fix-now (§3).

## 2. Gap analysis and one full review

One message, all read-only:

| Agent | Checks against | Finds |
|---|---|---|
| `auditor`, **drift** | the spec requirement by requirement; the technical design; `AGENTS.md`; every state the phase built against its design; self-hosted beside hosted | requirements no criterion or test reaches; departures with no decision record; anything that needs a plan or an organization to work |
| `auditor`, **duplication** | the whole codebase, not only the range | the same shape of logic, query, template part or fixture in more than one place; each new copy and where it should have reused one |
| one `reviewer`, `Aspect: all` | the whole range | with the findings the task reviews recorded, so they are not raised again |

`wf sensitive release/formward...feature/phase-N` decides the reviewer's model. Six separate reviews come once, before the release.

## 3. Decide each finding

Yourself, per `SKILL.md` "Findings":

- **Against an owner decision, wrong, or out of scope:** a question for the owner with your reasoning and your labelled pick.
- **Everything else is fixed:** a `phase-N/fix` task (a second `fix2`) through `SKILL.md` §1, on its own branch, one package or concern per round, its criteria the findings by id, one review and no re-review (a Critical's fix excepted).
- A departure from the design that is kept needs a decision record.

The phase is not finished while a fix is open.

## 4. The full gate

On `feature/phase-N`, in the background with `timeout: 7200000`, to a file:

    .claude/workflow/scripts/run-gates.sh --wait --full > <scratchpad>/phase-N-full.out 2>&1; echo exit=$?

Its lines are `gate.full=` in `workflow.conf`: every test with `-race`, and the browser tests in Chromium. It runs every line past a failure and names each one, so one run lists every fix. A failure is fix-now with its failing test first. A test that fails here and passes alone is a flake: fix its wait condition, never rerun to green.

## 5. QA round

`qa-runner`, as `AGENTS.md` §2 "QA round" says, with every acceptance criterion word for word. A failed criterion is fix-now, then the affected criteria are checked again.

## 6. Screens

Every state the phase built, opened by `ui-checker` at its widths and themes, screenshots in `planning/qa/phase-N/`.

## 7. The report

`planning/reports/phase-N-<slug>.md`, written by you. It is public: no price, customer, secret or unfixed weakness.

1. Scope: the range, the tasks, the criteria each closed.
2. Trace and gap analysis: drift and duplication.
3. The review's findings, and what was decided on each.
4. The full gate's results.
5. QA and screens: the criteria checked, failures, the evidence folder.
6. **Decisions I made myself**: routing calls and every `(lead, <date>)` case, task by task.
7. **Questions for the owner**: only what the sources could not settle, each with its options and your labelled pick.
8. What only the owner can do before this works for real (accounts, keys, DNS).

## 8. Merge and close

When no fix is open and the full gate passed on the branch's head, push that commit as `phase-end/phase-N` too
(`git push origin feature/phase-N:refs/heads/phase-end/phase-N`) and wait until GitHub's run of **that** branch has
finished green (`gh run list --branch phase-end/phase-N`). Only there do the long tests run, and only there is the minimum
of test coverage for each package asked: a green run of `feature/phase-N` has neither (owner, 2026-12-28). Push nothing
more to it until it has finished: a new push cancels it.

1. On `release/formward`: `git merge --no-ff feature/phase-N`. The tree is the one the gates passed on; if it isn't (the release branch moved), run them again.
2. `run-gates.sh --wait --full --done planning/progress/phase-N.md phase-N` (the base moved, so they run again).
3. Tick the phase in `planning/build-plan.md`, commit, and push when pushing is allowed.
4. The board, as `guides/board.md` says.
5. Remove the merged worktrees (`git worktree remove`, never `--force`). Deleting remote branches is the owner's: list them.
6. Tell the owner: what now works, the report's path, and the questions in it.
