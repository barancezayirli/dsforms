Task: <task> fix round <n> · <what the round fixes> (phase <N>)
Route: sonnet

Worktree: ../formward-T<n>, branch <branch> at <sha>. You are the only agent there.
Tests commit: <sha> (`Tests: <task>`, the test agent's reds for these findings), or "none: documentation only".
Task and Cases: <planning/epics/phase-N-<slug>.md "### <task>">. Findings and the lead's decisions (fixed; build exactly these):
planning/progress/phase-N/<task>-decisions.md, with <code.md, errors.md> beside it.

Findings to fix (each on its own):

- <id> (<severity>) — <file:line>: <what must change>. Test: <the test that decides it>.
  Route: sonnet
- <id> — <…>
  Route: sonnet

Not applied (recorded in decisions.md; nothing to do): <ids>.
Hand-off note: read planning/progress/phase-N/<task>-build.md; write planning/progress/phase-N/<task>-fix<n>.md.
Docs, same commit: <AGENTS.md or docs/ sections, ADR lines>.
<Documentation only: commit with `No-red: <reason>`.>

Build the rule, not the tests' examples: <the rules from the tests' brief, one line each>. A test passing is not the bar; an input the rule covers
that no test names must also hold.
Prefer the real implementation: parse with the library (net/url, go/ast), ask git, read what the tool reads; don't re-implement another system's
behaviour by hand (an address's encodings, the CSS cascade, SQLite's date and text rules). Where you must, say which cases yours leaves out.
Joining copies (the owner's no-copy rule): first list what each copy does (its branches, platforms, error paths) in the hand-off note; the joined
one keeps all of it, or the note says which behaviour went and why.
A test file you think must change: a `Test change:` line, and the test author checks it.

Done when: the tests of <sha> pass and every earlier test of the task stays green (narrow runs by package); `run-gates.sh --wait` passes, run to a file: `<scratchpad>/<task>-gate<n>.out`.
Commit message: `phase-N/<task>: <imperative title>`, naming the findings' ids, ending with `Co-Authored-By: Claude <model> <noreply@anthropic.com>`.
Report: per finding what changed and its test passing; the `Test change:` lines; run-gates.sh's exit and log path.
