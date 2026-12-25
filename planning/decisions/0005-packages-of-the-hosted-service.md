# 5. The packages of the hosted service

Status: Accepted (owner, 2026-12-22, with the plan of phase 2)
The owner's words: "modularity also must".

## Why
Accounts, plans and the opening of many databases are subjects of their own. Inside `store` and `handler` they would make both larger, and mix what only the hosted service has with what every install runs.

## Decision
- `internal/dbconn`, moved out of `store`: opening a database, its queue of writers, the copy a restore makes.
- `internal/access`, moved out of `store`: users, passwords, sessions, tokens and OAuth grants, for both kinds of database.
- `internal/plan`: what a plan allows. A leaf without a database.
- `internal/service`: the main database.
- `internal/orgs`: opens, keeps and closes organizations' databases.
- `internal/hosted`: the pages only the hosted service has.

## What follows
- `AGENTS.md` §3 names each package, in the task that makes it.

## Since then

- 2026-12-24, phase 2: `internal/roles` came with it: a leaf with the table of what an owner, an admin and a member may do.
