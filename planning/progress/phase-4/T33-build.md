# T33: built

`reach.Guard.Judge` (guard.go) and `twenty.Client` (twenty.go; answer.go is the one place an answer becomes an outcome, save.go the save, records.go the looks).
AGENTS.md §3 names both packages. All tests of 2ba16034 pass; pages_test.go is added.

## Decisions
- "Missing authentication token" is a lost key.
- A look ends as an error after 50 pages with more to come (`mostPages`, records.go), never as "nobody found".
- A company of ours that is gone is not linked. A refused value is found by sending the fields one by one, after the one request failed.
- `Judge` adds `reach.ErrNotWeb` for what is no http(s) address with a host. A host that ends in a number and is not found is refused.
- An address is judged with `sender.OneAddress`, in an install's way where the guard is open.

## Left
- `.claude/workflow.conf` `sensitive=` does not name `internal/reach` or `internal/twenty`; the guard stood under `webhook`, which it does.
- At the merge with T32: a webhook's run fails at once for `reach.ErrRefused` (its Doer's).
