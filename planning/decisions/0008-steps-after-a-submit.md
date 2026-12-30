# 8. One list of steps, and a run for each message and step

Status: Accepted (owner, 2026-12-25, with the plan of phase 4)
The owner's decisions: Twenty is the first CRM; Slack by a pasted address; Google Sheets and an own domain after launch (2026-12-21 and 2026-12-25).

## Decision
- What happens after a submit is rows in one table (`steps`), and what came of it is rows in another (`runs`), written in the transaction that lets a message in. One package, `internal/steps`, does them. The columns for an email address, a webhook and a page on a form, and those for tries and claims on a message, are read once, when a form is converted. Saving a step still writes them, so that the version before finds its forms working.
- New packages: `internal/steps` (does runs), `internal/twenty` (alone knows Twenty), `internal/reach` (every call to an address somebody typed; taken out of `webhook`), `internal/fields` (what a form accepts; pure).
- No new library: Twenty is five plain HTTP calls.
- A freebie's file is stored in the data file.

## What follows
- Arrival, "Not spam" and a freed message can't differ in what they start: all three write the same runs.
- An install gets a worker that tries again, which only the hosted service had.
- A new kind of step is a row, a `Doer` and a page. It has history, tries and "Try again" from the start.
- `AGENTS.md` §3 names the packages from the task on that brings each of them.
- Until now a held message got the very same answer as an accepted one. A form with a freebie is the one exception: the freebie isn't on the page of a held one.
