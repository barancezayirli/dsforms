Gap analysis: phase <N> — <drift | duplication>
Range: `release/formward...feature/phase-N` at <head sha>. Read only; read code with `git show <sha>:<path>`.

What the epic must do (the owner's, fixed): spec <planning/specs/phase-N-<slug>.md> · design <planning/designs/phase-N-<slug>.md> · tasks
<planning/epics/phase-N-<slug>.md> · ADRs the range adds or touches: `git diff --stat release/formward...<sha> -- planning/decisions/` ·
plan sections changed: `git diff release/formward...<sha> -- AGENTS.md`.

Drift: each requirement and criterion against the tests that carry its id and the code; each design edge row; each
departure from the design or the plan, and whether an ADR records it;
anything a self-hosted install would lose, see or have to set because of the hosted version.
Duplication: the whole codebase, not only the range: each shape the range added that already exists elsewhere, and
each shape now in more than one place.

Findings already recorded (do not raise again):

- <one line each>

Write the report to <scratchpad>/phase-end/<drift | duplication>.md and return it: each finding with file:line, what
differs or is duplicated, and where the existing one lives.
