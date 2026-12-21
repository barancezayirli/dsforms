Task: <task> · <title> — check of the test changes after <the build | fix round n> (phase <N>)
Route: opus (tests)
Mode: check

Task, criteria and Cases: <planning/epics/phase-N-<slug>.md "### <task>">.
Worktree: ../formward-T<n>, branch <branch> at <sha of the build or fix>. You are the only editing agent there.
Tests commit: <sha> (`Tests: <task>`). The build's commits carry a `Test change: <path>: <why>` line per changed file.

Listed by `.claude/workflow/scripts/wf test-check` (word for word, from the gate log <path>):
<the lines>

Also judge, from the builder's report (not listed by the script):

- <a test the builder removed, and the reason it gave>
- <a fixture's behaviour change described as a call site>

Also check each accepted file still tests the rule, not only its examples: a planted break of the rule (an input it covers that no case names)
must fail it.
Per file: accept it (`Test accepted: <path>`; `Skip ok: <path>: <line>` for a stub or skip that belongs), or restore
it to the Cases (`Test change: <path>: <why>`). A build defect found here is reported, not fixed.
Commit with `Tests: <task>` and those lines, ending with `Co-Authored-By: Claude <model> <noreply@anthropic.com>`. Then `.claude/workflow/scripts/wf test-check --base feature/phase-N` lists nothing.
Report: per file, accepted or restored and why; build defects found; the sha; `wf test-check`'s output.
