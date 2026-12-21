Task: <task> · <title> (phase <N>) — build
Route: sonnet

Criteria (the owner's words; build exactly these), from <planning/epics/phase-N-<slug>.md "### <task>"> "Criteria":

- <id> <the criterion, word for word>
- <…>

Cases and Interfaces: the same file's (every line). Read the whole task file; it is the contract.
Spec: <planning/specs/phase-N-<slug>.md> · Design: <planning/designs/phase-N-<slug>.md §…> · AGENTS.md: <sections> ·
Decisions: <ids>

Worktree: ../formward-T<n>, branch <branch> at <sha>. You are the only agent there.
Tests commit: <sha> (`Tests: <task>`). These tests decide when the task is done; <n> are red in <the narrow command>.
Stubs to replace: <paths and names>.

What to build:

1. <one step per module, with the names Interfaces gives>
2. <…>
3. Docs in the same commit: <AGENTS.md or docs/ sections, the ADR to write and its shape>.

Screen task: design <planning/design/…>, states <numbers>; a screenshot of each to planning/qa/phase-N/T<n>/. Slot: <n>. Sensitive area: <which | no>.
Hand-off note: read planning/progress/phase-N/<task>-<previous>.md; write planning/progress/phase-N/<task>-build.md.

Build the rule, not the tests' examples: <the rules from the tests' brief, one line each>. A test passing is not the bar; an input the rule covers
that no test names must also hold.
Prefer the real implementation: parse with the library (net/url, go/ast), ask git, read what the tool reads; don't re-implement another system's
behaviour by hand (an address's encodings, the CSS cascade, SQLite's date and text rules). Where you must, say which cases yours leaves out.
Joining copies (the owner's no-copy rule): first list what each copy does (its branches, platforms, error paths) in the hand-off note; the joined
one keeps all of it, or the note says which behaviour went and why.
A test file you think must change: a `Test change:` line, and the test author checks it.

Done when: every test of <sha> passes and the earlier tests stay green;
`run-gates.sh --wait` passes, run to a file: `<scratchpad>/<task>-gate.out`.
Commit message: `phase-N/<task>: <imperative title>`, ending with `Co-Authored-By: Claude <model> <noreply@anthropic.com>`.
Report: the commits; each criterion with its passing tests; the `Test change:` lines;
run-gates.sh's exit and log path.
