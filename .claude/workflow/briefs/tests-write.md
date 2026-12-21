Task: <task> · <title> (phase <N>)
Route: opus (tests)
Mode: write

Criteria, Cases and Interfaces: <planning/epics/phase-N-<slug>.md "### <task>" | planning/tasks/<task>.md>: its Criteria (<ids>),
Cases (every line) and Interfaces. Write exactly those cases.
Source note: <planning/progress/phase-N/<task>-source.md | none>. Hand-off note to write:
planning/progress/phase-N/<task>-tests.md.
Spec: <planning/specs/phase-N-<slug>.md §4–§5, the ids the task covers> · Design: <planning/designs/phase-N-<slug>.md §…, the E rows the Cases
cite> · AGENTS.md: <sections> · Handoff: <states> · Research: <planning/research/<file>.md, if the Cases cite it>

Worktree: ../formward-T<n>, branch <branch>, from feature/phase-N at <sha>. You are the only editing agent there.
Rules each case holds (state the rule, not only its examples — e.g. "no password in any output, however the address writes it"):
- <the rule, one line each, with the case ids it covers>
Test the rule with one case per behaviour and one per distinct way it can go wrong, so a build that handles only the named examples stays red; a
generated or exhaustive check only when the rule is over a range of values a person or caller really writes (testing/quick, a table of those
forms), never a sweep of shapes nobody writes. Tooling (testing.md §10): only the behaviour other code relies on. Where the behaviour mirrors another system (a parser, a browser, SQLite,
another service), take the expected values from running that system on the same input, and say so.
Stubs: <what the build will fill: the Interfaces' signatures, a schema file listed but empty, a fixture writer>
<Task-specific: a fixture to make and how, a test the Cases say stays unchanged, a call-site assertion that must
change (a `Test change:` line each)>

Commit message: `phase-N/<task>: Test <what> red`, with `Tests: <task>` and `No-red: test stage, the build makes these green`, ending
with `Co-Authored-By: Claude <model> <noreply@anthropic.com>`.
Report: the tests by criterion, each one's red, the stubs, the `Test change:` lines, the sha.
