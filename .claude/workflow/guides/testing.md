# Tests

Read by `test-author`, which writes each task's tests before its build (§6, §7), by the builders for the
tests they add, and by the review's tests aspect. Every acceptance criterion (AC) becomes at least one test, written
before the code.

## 1. A test must be able to fail for the right reason

- **Name the break.** Before writing the test body, answer: what change to the code should make this test fail, and
  is that change a bug or a decision? If you can't name one, the test checks nothing.
- **Watch it fail first**, against the real code, and check that the failure is the expected one (the behaviour is
  missing), not an import error, a typo or a missing fixture. `scripts/tdd.sh red -- <test>` runs it and records
  the red; it refuses a pass, a build error and a run that found no tests.
- **Expected values are written by hand.** Literals and hand-checked fixtures. An expected value computed by the code
  under test, or by its helpers, passes whatever the code does.
- **Test behaviour, not decisions.** Not "MAX_RETRIES is 5" but "a failing call is retried 5 times and the 6th never
  happens". A test that only fails when someone changes a constant or a wording sleeps through bugs.
- **Data big enough to reach the bug.** A filter tested with one row can't show it filters. Use enough rows, and the
  edge cases the AC implies (empty, one, many, the boundary).
- **For sensitive areas, break it on purpose.** Change the line the test covers, see red, restore. The reviewer does
  this too; a test that stays green under the change is reported. After restoring, clear cached builds (`go test -count=1`), or the next run can use the broken version.

## 2. The right level

| Level | Checks | Never |
|---|---|---|
| Unit | Logic and rules: the core, pure functions, one component's states | Real I/O |
| Integration | One boundary: the store against the real database, a handler against its router, an adapter against the real service, both sides of a contract | Whole flows |
| E2E | A flow that crosses processes and that lower levels can't prove: sign in, then do the thing, then see it from another session | Text, labels, formatting, validation messages, branches of one function: anything a unit or integration test can check |

Push each check to the lowest level that can prove it. An E2E test is slow and flaky by nature; it earns its place
only by proving the parts work together.

## 3. Every test names its AC

- A test that checks an AC carries its ID, in the test name or a comment on the same line: `NOTE-AC3`.
  `wf trace` reads these to find ACs with no test.
- One AC may need several tests at different levels. Each carries the ID.
- Tests that check no AC (a helper's edge case, a regression) are fine; they just don't name one.

## 4. Proof before "done"

- An AC is done when its tests ran **now**, after the last change, and passed. "Should pass", an earlier run, or a
  run of a different scope is not proof.
- The report lists each AC with its tests and the output tail of the fresh run. The lead checks the evidence itself.
- A check that isn't a test (a QA step, a manual measurement) is proven by what was run and what was seen.

## 5. Never

- Re-run until green, add a sleep, raise a timeout or skip a test. Find the cause (`debugging.md`).
- Weaken an assertion to make a test pass.
- Mock what the test is meant to check.

## 6. Choosing the cases

What a test suite catches is decided by which cases it holds, not by how its code is written. For each item a task is
held to (a spec requirement, a decision, a criterion, the task's own requirements, a design edge row), choose the
cases before writing any test:

- **Expected outcomes come from the item, never from code.** Read the requirement, work out what must happen, write
  that down; only then write the assertion. A test written by reading the implementation tests the implementation.
- **Equivalence classes and boundaries.** Split the inputs into classes the rule treats alike, and test one of each
  and both sides of every boundary: empty, one, many, the limit, one past it. A text rule gets inputs that look like
  its special cases and aren't: a name that looks like a handle, a path that looks like a URL.
- **States × events.** For anything with states (received, held, accepted, sent, failed), list each event that
  can arrive in each state the task touches (a second request, a late webhook, a cancel, a token refused, a crash between the call and the save) and what
  must happen. Most real bugs live in these cells.
- **"Always" and "never" rules get a property test** that generates the inputs or the event sequences (the
  `testing/quick` or a fuzz test) and checks the rule after every step. Three
  hand-picked examples can't prove "however it ends".
- **Rules with several conditions get a decision table**: each combination that changes the outcome is a case.
- **Failure paths are cases too**: what the user is told, what is kept, what is retried and how often, what is
  never written.
- **Concurrency**: when two things can run at once, a case for each order that matters, forced by the test's fakes
  and real transactions, never by sleeping.

A case nobody can test without changing the code (no seam, no fake) is a question for the lead, not a skipped case.

**One driver per module.** Tests of one module drive it through one test driver (the struct that holds the fakes and
the clock, its step runner, its queries), kept in the module's test support file. Before writing a helper, find the
module's driver and extend it; a second driver for the same module is a duplication finding.

## 7. The test stage

Before each task's build, `test-author` writes its tests, separately from the agent that builds it:

1. **The tests**, in test files (`_test.go`, `e2e/*.spec.ts`), at the lowest level that proves each case (§2), named as behaviour sentences, each
   carrying the ID of the item it checks (`NOTE-R2`, `NOTE-AC1`).
2. **Stubs** for what the tests call that doesn't exist yet, and nothing else: the signatures in the task's
   Interfaces (or an internal entry point the test author names and reports), with bodies that fail (`panic("todo")`), so the
   tests compile and fail on their assertions or the stub, never on a build error.
3. **Red, proven.** `tdd.sh red` on each new test. A test of behaviour that already exists passes at once, so break
   the line it covers in a throwaway worktree, see red, and record it.
4. **One commit** of the tests and stubs, with a `Tests: <task id>` line in its message, and `No-red: test stage`
   (the red-first hook wants a green only the build can make).

The builder then makes them green. It may change a test from that commit only with a reason, one line per file in its
commit message: `Test change: <path>: <why>`. After the build, `wf test-check` (a gate) lists every stub or
skip left in the task's diff and every change to a file of the `Tests:` commit, with its reason. Anything listed goes
to `test-author` again, fresh, which restores a test whose change the spec doesn't support, accepts one whose reason holds, and sends unfinished code
back to the builder. It records what it accepts in an empty commit: `Tests: <task id>`, a `Test accepted: <path>`
line per test file, and a `Skip ok: <path>: <the line>` line per stub or skip that belongs in the code. A test
file is checked against what it should be after every `Tests:` commit and accept line of the branch, and only when the branch changed it.
A merge of two tasks needs no new accept line when it is exactly what git makes of both sides' accepted changes; a line changed, or one side dropped, while merging does.

**Follow-up tests** (`Mode: add`): after the first tests, every further test of the task (a review finding's, the cross
cases a merge brings) is written by `test-author`, from what
names the failing case, beside the first tests and in the same driver, with its own `Tests:` commit. It is still not
the builder.

## 8. Slow tests, and tests that depend on the machine

- **A slow test is marked, and a task's gates leave it out.** A test is slow when it drives a long flow, imports thousands of rows, or waits on wall time. A Go one is named `TestSlow_…`; the full gate at the phase's end runs it. The test author marks them; a builder who adds one marks it.
- **An unmarked slow test fails the gate** once `slow_limit=` in `workflow.conf` is on: mark it, or make it faster. It is never a reason to raise the limit. The gate judges a test by its time alone: one over the limit among the others is run up to three times by itself, and its best time counts, divided by how much slower than idle the computer was meanwhile, since a busy computer makes any test slow. More than eight are first timed eight at a time, with nothing taken off; one within the limit there is within it alone, and only the others are run by themselves.
- **No test depends on how fast the machine is.** This computer is never quiet. Wait for a named condition (a value reached, a count past a baseline captured before the action) with a deadline that names what it waited for, never a sleep or a longer timeout; use the fake clock for timers. Never wait for a queue to be empty or a stream to stop. A test whose result changes with load is a bug in the test.
- **A test that fails in a task's gates and passes alone is a bug** (isolation: shared state, a port, a temp folder, an order; or timing), and goes to the test author that round. It is never rerun to green. `run-gates.sh` runs each failed test once, alone, only to say which it is; the gate stays failed either way.

## 9. This project's layers

| Layer | How |
|---|---|
| Pure rules (`screen`, `redact`, `urlsafe`, plans and limits) | Plain Go tests, milliseconds, no fakes |
| Store and schema changes | A real SQLite database: `:memory:`, or a file when the file is the point; an upgrade starts from the last release's schema with rows in it |
| Handlers, MCP tools | Requests against the router; every route and tool has an access test; hosted and self-hosted both |
| Other services | A local server answering with recorded, anonymised responses |
| Templates | The real template executed with data that takes every branch |
| Flows | Playwright in `e2e/`, for what crosses the browser and the server. The task that creates `e2e/` adds the `make e2e` and `make e2e-changed BASE=<commit>` targets the gates already look for |

`AGENTS.md` §7 holds this repository's own testing rules; where it says more than this guide, it wins.

Coverage minimums (`make cover`: 90% for a sensitive package, 80% elsewhere) are checked before the release, not per task, by the tests of all packages together. Coverage shows a line ran, never that a test would notice it break: a package under its minimum gets tests for behaviour nobody checked, never tests that only run lines.

## 10. Tooling

What checks the product and never ships (`tooling=` in `workflow.conf`: the workflow's scripts, hooks and tool, the Makefile, `internal/astcheck`, `e2e/support/`) is held to less:

- **Tests:** one for each behaviour other code relies on, and one for each distinct way it fails. No sweeps, no tests written to raise a percentage. Tests first still.
- **Gates:** no coverage minimum.
- **Review:** one per round, on Sonnet, about what makes a gate pass a broken change, hide a failure, or lose work.
