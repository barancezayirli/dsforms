Task: <task> fix round <n> · <what these tests are for> (phase <N>)
Route: opus (tests)
Mode: add

Worktree: ../formward-T<n>, branch <branch> at <sha>. You are the only editing agent there.
Task and Cases: <planning/epics/phase-N-<slug>.md "### <task>">. The lead's decisions on each finding (fixed; test exactly these):
planning/progress/phase-N/<task>-decisions.md — read it whole.

Rules each case holds (state the rule, not only its examples — e.g. "no password in any output, however the address writes it"):
- <the rule, one line each, with the case ids it covers>
Test the rule with one case per behaviour and one per distinct way it can go wrong, so a build that handles only the named examples stays red; a
generated or exhaustive check only when the rule is over a range of values a person or caller really writes (testing/quick, a table of those
forms), never a sweep of shapes nobody writes. Tooling (testing.md §10): only the behaviour other code relies on. Where the behaviour mirrors another system (a parser, a browser, SQLite,
another service), take the expected values from running that system on the same input, and say so.

Write, against the unfixed code, and record each red (`.claude/workflow/scripts/tdd.sh red`):

1. <finding id> (<severity>): <the failing case: input → the wrong output today → what it must be>. Where: <the
   test file, beside which test; extend the module's driver>.
2. <…>

Missing tests (no red; say how each assertion was confirmed, by a break restored from a snapshot):

- <finding id>: <the assertion missing, and the helper to reuse>.

No test for: <ids, one line why each: no behaviour a caller sees>.
<A test that must change: `<path>`, with the lead's decision as its `Test change:` reason.>

Commit message: `phase-N/<task>: Test the review's findings red`, with `Tests: <task>`, ending with `Co-Authored-By: Claude <model> <noreply@anthropic.com>`.
Report: each test by finding, its red or how it was confirmed, any stub, the sha.
