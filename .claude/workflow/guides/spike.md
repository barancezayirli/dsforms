# A spike

A spike answers one unknown a build hits, by measuring it: "which library?", "is it fast enough?", "does the OS
allow it?". It serves the build. Its verdict goes into the epic's technical design, and it is done.

A spike is not research. A question that is the work itself (a new algorithm, a model, an open problem with many
rounds of experiments) belongs in a research paper, not here.

## When one opens

- **In the epic's plan step** (`guides/epic.md` §0, research): an unknown that only a measurement settles. Claude
  proposes the spike, with its question, options, bar and rough cost; it runs when the owner says yes.
- **When the owner asks** ("let's spike this").

It is run by a `researcher` agent, briefed with this guide and the file's path.

## The file

`planning/spikes/<slug>.md`, and its scripts in `planning/spikes/<slug>/` so it can be run again.

```markdown
# Spike: <the question in a line>
Asked by: <epic or task, or "owner"> · <date>
Question: <what the build needs to know>
Options: <the candidates, or "feasibility" for a yes/no>
Bar: <what an answer must reach, in plain units, set before running>
Method: <the exact command(s); the scripts in planning/spikes/<slug>/>
Repeats: <n, and why that is enough: how much identical runs differ>

## Results
| option | <measure> | <measure> |
|---|---|---|

Every number here came from the Method's commands. Rows that were run and failed stay, with why.

## Verdict
<Passes or fails the bar, per option, in one or two sentences.> Bearing on: <the decision it feeds>.
```

## Rules

- **The bar is written before the first run.** A result under it is reported as under it, however close.
- **A failure is said first and plainly.** "Fails the bar under double talk", then why.
- **No pick.** The verdict says which options pass the bar; the owner and the technical design choose.
- **Spike code is throwaway.** No TDD, no code review, no fixes from a review. It is kept only to re-run.
- **Numbers come from runs.** Never from memory or a vendor's page; those are background, marked `[⚠]` or `[DOC]`.

## When a spike opens a real question

When no option passes and nobody knows why, or a result contradicts what the design assumed, the verdict says so
and ends with: "This looks like a research question, not a spike: <the question>." The owner decides whether it
becomes one. The spike never starts research on its own.
