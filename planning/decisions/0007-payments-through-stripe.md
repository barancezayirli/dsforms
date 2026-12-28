# 7. Payments go through Stripe, with its own library

Status: Accepted (owner, 2026-12-24, with the plan of phase 3)
The owner's decisions: Stripe takes the payments and is the seller; plans, prices, limits and extras are set in Stripe; email is an extra with a number a month.

## Decision
- Stripe's official Go library is the sixth direct dependency. This is money, and the protocol is not ours. It adds about 2.5 MB to the program.
- Only `internal/stripepay` imports it. Everything else speaks to the interface `Till`, and the tests to `internal/stripepay/stripetest`.
- New packages: `internal/pay` (the rules, no I/O), `internal/stripepay` (Stripe), `internal/takeout` (everything of an organization in one file).
- Stripe holds the truth about what is sold and paid; the main database holds a copy. News from Stripe is only a reason to look, never a fact.

## What follows
- An install has no Stripe settings, asks Stripe nothing, and shows no price and no plan.
- Without Stripe's settings the hosted service works as before, with plans set by command.
- `AGENTS.md` §3 and §4 name the packages and the library from the task on that brings them (T18, T20, T28).
