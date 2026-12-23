# T1 · build stage

Commit: `phase-1/T1: Hash passwords cheaply inside Go tests`. The gate passed on it (all 6).

## Done

- `passwordCost()` in `internal/store/store.go`, beside `CreateUser`; used by the three places that hash.
- `.claude/workflow.conf`: `slow_limit=10` on.
- `-timeout` per package is 5m in `.github/workflows/test.yml`, `scripts/go-test.sh` and `scripts/cover.sh` (was 25m, 40m, 40m); the comments about hashing time are gone.

## Passes

- Full suite, `-race -count=1`: 22 s wall on a busy machine (load 38, 16 cores); slowest package `internal/handler`, 19 s.

## Left

- T1-AC1 is not shown: it needs a GitHub run of the task's last commit. `test.yml` runs only on pushes and pull requests to `main` and `release/formward`, so pushing this branch starts none.

## Unchanged on purpose

- README, docs and templates say passwords are bcrypt at cost 12, which is still true.
