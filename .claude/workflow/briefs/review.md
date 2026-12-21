Review: <task | the phase's end> · <title> (phase <N>) — <aspect>
Route: <sonnet | opus (sensitive)>
Aspect: <all for a task or a phase; before a release one of code | errors | tests | types | comments | simplify>
Sensitive: <yes (`wf sensitive <base>...<head>`; run with model: opus) | no>
Range: `git diff <base>..<head sha>` (<sha> tests, <sha> build, <sha> fix…). Changed: <n> files.
The code to read hardest: <paths and symbols>.
<An editing agent is in the worktree at the same time: read committed code with `git show`.>

Task, criteria and Cases (the owner's, fixed): <planning/epics/phase-N-<slug>.md "### <task>">. Spec: <…> · Design: <…> · AGENTS.md: <sections> · Decisions: <ids>.
Sibling tasks covering the same requirements: <ids, or none>. Consumes: <the task's Consumes line>.
Red-first record: <git dir of the worktree>/workflow-tdd.log.

Findings already recorded (do not raise again):

- <one line each, or none>

Look hardest at:

- A rule the tests only sample: an input the rule covers that no test names (another encoding, value type, receiver form, platform).
- Another system's behaviour re-implemented by hand (a parser, the cascade, SQLite's date and text rules): where it differs.
- Copies joined into one: a branch, platform or error path one copy had that the joined one lost.
- Self-hosted: a feature that needs a plan or an organization, or an upgrade that loses or changes something stored.
- <the risky seam, as a question with its edge inputs>
- <…>

Tooling (guides/testing.md §10: workflow scripts, the Makefile, astcheck, test support): report a Critical (a gate that passes a broken change,
a helper that hides a failure, lost work or data) with its proof; list anything else in one line each, without hunting code shapes nobody writes.

Write the report to <scratchpad>/review-<task>/<aspect>.md and return it.
