# T15 · build, first part

Done: the check of the minimums (scripts/cover.sh), the faults the tests found, the dead lines of T15-tests.md.

## Decisions
- cover.sh: what `tooling=` holds is matched against the folder with a slash, so `Makefile$` does not make "." tooling.
- `RequireAuth(store, page...)`: only `ErrNotFound` signs out. Otherwise 503 with `Retry-After`: plain words for a part of a
  page, the 500 page for a browser (main.go `requireSignIn`), JSON `{success:false,error}` for whoever takes no HTML,
  as the webhook test's button reads it.
- An empty `email` is left out in the screener after `SenderOK` (`Screener.DropEmptyAddress`). The same name sent twice with
  the first one empty stays refused.
- **Not held by a test of the tests stage:** a form sent with only an empty `email` is refused as "no form data". Seen
  once with a throwaway test, both ways of sending.
- mcpserver: `mark_spam` was the only tool that said "failed" after its work was done.
- New tests of the build: addr/empty_sender_test.go (the package had fallen under 90), auth/unread_test.go (each form of
  the 503). Each went red on broken lines.

## Left for the second part
`make cover` fails on: "." 72.2, backup 87.4, broadcaster 55.6, sqlfile 81.9, store 79.1 (addr is 100 now).

## Gate
`go test ./...` and `make e2e` (505) pass. run-gates.sh stopped twice at 5/6, on slow_limit alone:
`TestAPageIsWholeOrSaysThatItIsNot` (internal/handler/refused_test.go:19) took 11.85s and 11.12s alone, load 66 to 92.
It is a test of the tests stage, so the build did not mark it slow. e2e-changed (6/6) was not reached. Not pushed.

## The review's C1 to C5
- C1: `RequireAuth(store, unchecked http.Handler)`; signing out hands a sign-in that can't be checked to `Logout` itself.
  Every other address has `auth.TryLater(page)` (nil: without a page). This replaces `page...` above.
- C2: every package of `go list ./...` needs a figure or "[no statements]"; tooling is not asked for.
- C3: the comment of `addr.DropEmptySender`. C4: `errTokensUnread`, 500 "internal error"; locked out hears what the others do.
- C5: `validate` gives the failure to read as an error, and `renderForm` takes it and no banner text.

## Gate after C1 to C5 (9442419)
`go test ./...`, `make e2e` (505), `make fmt-check lint` and `make test-changed` (race) pass. run-gates.sh stops at 1/6,
test-check: the 11 test files with `RequireAuth(…, nil)` have their `Test change:` lines and wait for the test author's
`Test accepted:` commit. So the slow_limit check and e2e-changed did not run in the gate. Not pushed.

## The last build
- 2f9d06a: an answer not written is kept with `Work.AtStop`; stop.go also reports when something was given up and nothing is left.
- b64f989: main.go by subject, moving only. Merge of feature/phase-1: d574376.
- `go test ./...`, `make cover` and gates 1 to 5 pass. e2e: 504 of 505; `e2e/workflow.spec.ts:64` wants the old `go test`
  command of .github/workflows/test.yml, which the merged GitHub step changed. Not pushed.
- Seen once under load: `TestAStopRecordsWhenATokenWasLastUsed` found -wal and -shm beside the data file (60 runs alone pass).

## The strict review
- V1, V2: `writeKept` lets go of the answer, then counts it as "email" while it tries it.
- V5: the sweep of uploads and of unfinished backups take only names the program makes; `filesNamed` takes patterns.
