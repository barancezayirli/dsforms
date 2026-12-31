# 6. What only the hosted service has stands apart

Status: Accepted (owner, 2026-12-22, with the plan of phase 2)
The owner's decision: organizations exist only on the hosted side, and a self-hosted install has every feature, no limits, and never sees a plan.

## Decision
- `HOSTED_DIR` turns the hosted service on. Without it there is no front door, no main database and no page of it.
- Nothing an install runs imports `internal/hosted`, `internal/orgs` or `internal/service`. What a page asks about limits and roles goes through interfaces that `handler` declares; an install gives the answers "no limit" and "yes".
- The organization a page shows stands in its address, and is never remembered beside it.

## What follows
- Phase 1's tests run unchanged against a self-hosted build, in every task of the phase.
- A test compares the imports, so that a hosted package can't slip into an install's pages.

## Since then

- 2026-12-24, phase 2: `internal/cli` is the exception. An install and the service are one program with one set of commands, so it imports `orgs` and `service`; without `HOSTED_DIR` it runs nothing of them. `AGENTS.md` §3 says so.
- 2026-12-31, phase 6: `internal/website`, `internal/legal`, `internal/ownermcp` and `internal/usage` stand apart in the same way (decision 11).
