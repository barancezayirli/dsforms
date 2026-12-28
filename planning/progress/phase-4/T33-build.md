# T33: built

`reach.Guard.Judge` (guard.go) and `twenty.Client` (twenty.go; answer.go is the one place an answer becomes an outcome, save.go the save, records.go the looks).
AGENTS.md §3 names both packages. All tests of 2ba16034 and, after the review (T33-decisions.md), of c625af45 pass.

## Decisions
- "Missing authentication token" is a lost key.
- A look ends as an error with more to come after 50 pages of people and 10 of companies (`kind.pages`, answer.go). For a company that costs the company alone.
- One way of writing to a person: `Client.write` (save.go). Answers are read as a stream (stream.go), and of a record only what is asked (records.go).
- `Person.CompanyLabel` is new, for the note when the company can't be settled; "" is "Company". T36 fills it; its test is still to come.
- A save has 2 minutes. Runs of one connection go one after the other: T36 holds that and tests it.
- `reach.Reason` words the failures of both webhook and twenty.
- A company of ours that is gone is not linked. A refused value is found by sending the fields one by one, after the one request failed.
- `Judge` adds `reach.ErrNotWeb` for what is no http(s) address with a host. A host that ends in a number and is not found is refused.
- An address is judged with `sender.OneAddress`, in an install's way where the guard is open.

## Left
- `.claude/workflow.conf` `sensitive=` does not name `internal/reach` or `internal/twenty`; the guard stood under `webhook`, which it does.
- At the merge with T32: a webhook's run fails at once for `reach.ErrRefused` (its Doer's).
