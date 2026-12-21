Task: T<n> · <title> — the one Opus retry (phase <N>)
Route: opus (escalated)

Worktree: ../formward-T<n> · Branch: phase-N/t<n>-<slug> at <sha>. You are the only editing agent there.
Tests: <sha> (`Tests: T<n>`). Task and Cases: <planning/epics/phase-N-<slug>.md "### T<n>">.
What failed, after the first fix round: <gate log tail path | the review finding that came back, with its id>.
Earlier attempts: planning/progress/phase-N/T<n>-build.md, handoff-fix<k>.md (what was tried and why it failed).

Fix the cause, not the symptom; follow `.claude/workflow/guides/debugging.md`. A design question stops you.
Hand-off note to write: planning/progress/phase-N/T<n>-escalation.md.
Done when: the failing test or gate passes and `run-gates.sh --wait` passes to `<scratchpad>/T<n>-gate-esc.out`.
Commit message: `phase-N/T<n>: <imperative title>`. Co-Authored-By: Claude <model> <noreply@anthropic.com>
Report: the cause, the fix, tests and sha, gate exit and log path.
