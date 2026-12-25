# 4. One database for each organization, and a main one for who belongs where

Status: Accepted (owner, 2026-12-22, with the plan of phase 2)
The owner's words: "yes, one database per org" and "for multi dbs also think about tracking the counts under the main db".

## Why
A hosted service holds many customers' messages. With one shared database every query must name the organization, and one that forgets it shows a customer someone else's messages. Self-hosted installs already run on one file each.

One shared database is the more usual way. It makes moving between regions and changes to every customer's tables easier. We give that up for the separation, and because pages, tools and background work stay the ones an install has.

## Decision
- Each organization has a database with an install's tables, without accounts.
- The main database holds accounts, organizations, members, invites, tokens, plans, counts, and which form belongs to whom. It never holds a message.
- A database is opened when it is needed and closed when it is unused.

## What follows
- Every SQL statement lives in `store` (an organization's or an install's work), `access` (people and what lets them in) or `service` (the main database). The rule "all SQL lives in `internal/store`" becomes this one.
- A write to two databases can't be one step: the order is fixed in the design (§2, §4), and a nightly round puts right what a crash left.
- `AGENTS.md` §3 and §5 say so, in the tasks that do it (T1, T3).
