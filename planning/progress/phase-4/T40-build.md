# T40 build: hand-off to the screen-builder

Built (beneath the pages): `store/leaving.go`, `left_at`/`leave_key`/`waitlist_left`, restore
carry-over, exports, the link and RFC 8058 heads, the worker and confirmations, the address
`/w/{waitlist}/leave/{key}` (`handler/leave.go`), the limits, the guide paragraph.

## Yours
- `templates/leave.html`, added to `handler.Pages` as `Bare`. Until then the address answers with
  the status in words. Data is `handler.LeavePage{AssetVer, State, List, Email, From}`; States
  `ask`, `left`, `back`, `dead`. Words: `leave_test.go`. Buttons post to the same address, field
  `do`, values `leave` and `join` (`LeaveField`, `LeaveGo`, `LeaveJoin`). It goes in no frame.
- Owner pages: `WaitlistEntry.LeftAt` marks who left; the write page's count is already
  `CountSubscribed` (left = `CountEntries` - `CountSubscribed`). Its words for some and all left,
  the card and the list counts (`leave_pages_test.go`) are yours.

## For the test author (nothing changed here)
- `box.has` is declared twice (T32 `runs_test.go`, T40 `leave_test.go`): `internal/store` tests
  don't compile.
- `fakeStore` (broadcaster_test.go) needs `LeaveKey`.
- Lists: schema testdata (`left_at`, `leave_key`, `waitlist_left`), `failing_test.go` (LeaveKey,
  Leave, JoinAgain, Left, Linked, EntryOf, CountSubscribed), takeout `guard_test.go` (the same
  columns; `leave_key` and `waitlist_left` are not in the file), `hosted_apart_test.go` callsOf.
- Older assertions that a waitlist email has no link: `handler/confirmation_test.go` (three
  tests) and `broadcaster/broadcast_email_test.go` (`TestEachPersonReads...`, `TestWhatAPersonTyped...`).

## Choices and limits
- `store.Linked`, `EntryOf`, `CountSubscribed` are beside the Interfaces.
- An older version knows nothing of `left_at`: it writes to who left (in the guide).
- Finding a key scans its list (the store tests fix the indexes); links of nobody are limited.
