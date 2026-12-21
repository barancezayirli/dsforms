# The workflow

How Formward is planned, built and released with AI agents. It belongs to this repository: no plugin, nothing to install beyond Go, git, `jq` and `perl`. The contract is [`AGENTS.md`](../../AGENTS.md) §2; people contributing by hand need only [`CONTRIBUTING.md`](../../CONTRIBUTING.md).

- `.claude/skills/`: `brainstorm` (plan with the owner), `write-spec`, `write-task`, `run-epic` (tasks, waves, phase end), `release`.
- `.claude/agents/`: one agent per kind of work, each with its model, effort and tools. The table is in `run-epic`.
- `hooks/`, wired in `.claude/settings.json`:
  - `guard-main`: no source changes on `main`;
  - `guard-remote`: no merging a pull request, no push to `main`, no tags or releases, no forced push;
  - `red-first`: a commit of source needs a red and a green run;
  - `no-discard`: no throwing away uncommitted work;
  - `quiet-gates`: no flooding the context; `bounded-waits`: no wait without a deadline;
  - `route-check`: each agent on its model.
- `scripts/`: `run-gates.sh` (the gates), `tdd.sh` (red and green), `wf` (the Go tool's wrapper), `self-test.sh`.
- `tool/`: the Go tool, its own module, standard library only: `test-check`, `junit`, `alone`, `affected`, `e2e-scope`, `sensitive`, `sensitive-dirs`, `trace`.
- `guides/`, `briefs/`: what the skills and agents cite, and the brief templates.
- `.claude/workflow.conf`: the gates and settings the hooks and scripts read. `.claude/guard-main.cases`: the guard's own cases.

After editing any of it: `.claude/workflow/scripts/self-test.sh`. The gates run it when a branch changes the hooks, scripts, tool or settings. The scripts run on macOS's own bash 3.2 and on Linux; keep both working.

## What is checked when

| | Every task | Every phase | Before the release |
|---|---|---|---|
| Tests | failing tests first; the changed packages and what depends on them | every test, with `-race` | every test, with coverage minimums |
| Browser | when a page changed, in Chromium | every spec, in Chromium | Chromium, WebKit and Firefox |
| Review | one, on Opus for a sensitive path | one full review, and the gap analysis | six, one per aspect, and a security review |
| By hand | the evidence for each criterion | the QA round | the QA round on an upgraded install |

**Mutation testing is left out until the first version is ready** (owner, 2026-12-21); then it is decided again. `run-gates.sh` already takes a `mutation=` line.
