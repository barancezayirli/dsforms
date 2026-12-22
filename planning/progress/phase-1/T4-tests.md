# T4 · tests stage

Commit: the one with `Tests: T4` on `phase-1/t4-split`. No stubs, no skips. No existing test changed.

## Where the tests are

| Item | Test (`layout_test.go`, root package) | Now |
|---|---|---|
| AC2 | `TestNoFileOfTheStoreOrTheHandlersIsTooLong`, every file on disk, subfolders too | red: `store.go` 1,731, `admin.go` 942 |
| AC2 | `TestTheLengthCheckNamesEachFileThatIsTooLong`: 750, 751, a long string, a long test file | green: it tests the check |
| AC1, review | `TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview`: the names in design §3a and every file on disk | red: `forms.go`, `submissions.go` of the handlers |
| AC1, review | `TestTheReviewCheckFindsAFileMadeOutOfASensitiveOne` | green: it tests the check |
| AC1, same code | `planning/progress/phase-1/T4-same.go`, run by hand once; nothing builds it | 239 and 386 pieces, none differ |
| AC1, tests unedited | the second command below | nothing listed |

The two green ones were seen red on a broken check, each in a clone of its own.

## How the lead and the reviewer prove the move

From the worktree's root, on the committed branch:

    go run planning/progress/phase-1/T4-same.go $(git merge-base feature/phase-1 HEAD) HEAD; echo exit=$?
    git diff --name-status $(git merge-base feature/phase-1 HEAD) HEAD -- '*_test.go'

The first must end with `exit=0` and "0 differ" twice; 1 lists what only one side has, 2 means it could not tell. The second must list `A layout_test.go` alone. Then `go test ./...`.

Tried in clones. A move of everything: 0. Each of these: 1. One character of a body, of a comment or of a constant; a dropped comment, beside a function or between two declarations; a comment parted from its function; a renamed, new or dropped function; a heading comment on a new file; `math/rand` for `crypto/rand`.
It does not see the order of the pieces, so a comment that stands alone can land in the wrong place (only `chart.go` has one, and it does not move), nor whether a piece is in the right file: read those.

## For the builder

- A new file gets no heading comment of its own, and a `const ( … )` or `var ( … )` group stays whole. Both count as a change.
- `sensitive=` in `.claude/workflow.conf` needs `forms|submissions` among the handlers. The store's folder is there already.
- A trial split by the names in §3a passed every Go test with no test edited; the longest file was 537 lines.
- No Go test reads `store.go` or `admin.go` by name, so there is no `Test change:` line. `e2e/command.spec.ts:185` changes `internal/store/store.go`, which stays. `internal/backup/restore_test.go:502` and `internal/handler/quarantine_submit_test.go:435` name `store.go` in comments only: leave them.

## Decisions

- The review check works from the other side: a handler file is in `sensitive=` or in `normallyReviewed` (six files of today; `digest.go` mails text a stranger typed, so it is sensitive). So any later file fails until someone chooses. If T5 adds a file to `internal/handler`, it goes red at the merge, on purpose: add the file to one of the two.
- The check is a root test, not one of the workflow tool's: those run only when the workflow changes.
