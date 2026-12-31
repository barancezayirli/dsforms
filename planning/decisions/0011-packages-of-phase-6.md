# 11. The packages of phase 6

Status: Accepted (lead, 2026-12-31; the design that the owner approved on 2026-12-30 has them, but `weekly` and `date`)

## Decision
- `internal/website`: the pages for strangers, inside the hosted program. An install has none of it.
- `internal/legal`: the four legal texts, filled from settings, each sentence with what holds it.
- `internal/ownermcp`: the tools of the agent that runs the service, a server apart from the one that customers' agents use.
- `internal/usage`: what the hosted service sends to OpenPanel.
- `internal/weekly`: an install's usage data, off until somebody turns it on. It is a package of its own because an install runs it, and nothing an install runs knows of `usage`.
- `internal/date`: how a day is written, which pages, emails and texts share.

## What follows
- `AGENTS.md` §3 names each with what it may import. Those that take in what strangers send, that say what the law asks for, or that act on customers are on the list for the strict review.
