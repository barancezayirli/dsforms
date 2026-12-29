# T40: the tests, before the build

Commits with `Tests: T40`. Each test was run alone by `tdd.sh red` and fails at a stub or an assertion. Two are green already and stay so:
`TestAnAddressToLeaveByAddsNoLine` and `TestNoOtherEmailHasAWayToLeave` (internal/mail). They were then all run on a throwaway version of the whole
feature, outside the repository: all green there, the root ones for an install with the race detector too, and ten faults put into it were each caught.

## Stubs to build
- `internal/store/leaving.go`: `LeaveKey`, `Leave`, `JoinAgain`, `Left`, and `JoinedBy` (`ThePerson`, `AStep`).
- Fields that nothing fills yet: `WaitlistEntry.LeftAt`, `WaitlistEntry.By`, `Joined.Left`, `letter.Letter.Leave` (the whole address of the link).

## Where the tests are
- AC42: `leave_pages_test.go`, `internal/takeout/leave_test.go`, `e2e/leave.spec.ts` (1280 and 390, install and hosted, without scripts at 390).
- AC43, AC44: `leave_test.go`, `hosted_leave_test.go`.
- AC45, AC46: `internal/store/leave_test.go`, `leave_sending_test.go`, `leave_pages_test.go` (the page to write is open), `hosted_leave_test.go`.
- R20: `internal/letter/leave_test.go`, `internal/mail/leave_test.go`, `leave_sending_test.go`, `leave_log_test.go`.
- R21: `internal/store/leave_restore_test.go`, `leave_restore_test.go` (upload, guide), `hosted_leave_test.go` (`org restore`).

## Choices where the design says nothing (to be overruled)
- Pages: `GET` and `POST /w/{waitlist}/leave/{key}`. A link of nobody is 404 in every way of asking; any post that is not one of ours or of a mail
  program is 400, also one that is too long; 429 once an address has used up its limit on links of nobody. A link that somebody has costs nothing.
- Who has left and opens the link sees "You have left the list" with their address, as drawn. The question never names it.
- A confirmation goes 3 times in any 24 hours at most to one address, whatever its capitals. On hosted each sign-up counts; on an install only one
  that brings somebody back (decided in the review).
- Coming back answers the website as the first time did, with the old position. The email has the name that was typed the first time.
- The page to write: "1 person unsubscribed and gets nothing.", no such line when nobody left, "Everyone on this list has unsubscribed." when all did.
  The counts of the list and of its card say 0 too, as drawn.
- The column is `left_at`, right after `joined_at`, in the CSV and in the file with everything, and empty for who is on the list.
- The key is also not in why an email failed, on the page of a sending and in the data: a mail server may quote the link.
- The heads of RFC 8058 go only with an https address. On http the foot has the link.
- An email that is with the mail server as its person leaves loses its line in the sending, as with a removal today.
- "Join again" sends no email, also not a confirmation that was owed before they left. An owed one for who came back by signing up is not lost.
- Of two spellings each one's link leaves both, also after they came back.
- `LeaveKey` is added beside the Interfaces. It gives `ErrNotFound` for who left, waits or is not there: no email goes to them.
- After a restore: who left and was removed since is remembered as having left. What a deleted list knew goes with it.

## What T37 has to ask
- `TakeEntry` with `By: store.AStep`: `Joined.Left` means "Left the list", `Joined.Already` "Already on the list". Nothing is changed in either case.
- `store.Left(list, email)` for a look without a change. That a step takes nothing of the plan is T37's own.

## Existing tests that the build trips, and why
- Lists that a new column, table, route or page belongs in: `internal/store/schema_test.go` with its `testdata/schema-*.txt`, `failing_test.go` (each
  method in trouble), `upgrade_data_test.go`; `internal/takeout/guard_test.go`; `inAFrame` in `visitor_pages_test.go`; `every_address_test.go`,
  `hosted_apart_test.go`, `log_ids_test.go`; `e2e/support/pages.ts` and `service-pages.ts`.
- Fakes that need what the worker or a handler asks next: `internal/broadcaster/broadcaster_test.go`, `internal/hosted/plan_mail_test.go`.
- Changed here already, for the new column alone: `internal/handler/waitlist_export_test.go`, `large_export_test.go`, `internal/takeout/takeout_test.go`.
  `internal/letter/letter_test.go` leaves the new field out of its words.

## Not tested, or left for QA
- A leaving in the same instant as a restore.
- "This week 12 new" is drawn beside the counts and is not on the page of today; no case of T40 asks for it. "Made with Formward" under an email neither.

## After the review
- `internal/store/leave_spellings_test.go`: other capitals in a copy than here, the links of one person, the query plan of a link.
- `leave_owed_test.go`: an install sends the confirmations it owes, in the round and at a start, and none twice after a stop or a kill.
- `leave_limits_test.go`: who counts for the 3 a day, what a day is (install and hosted), and a limit of its own for links of nobody.
- `leave_names_test.go`: names set apart in the sentence, and the page by each link of one person. `leave_restore_test.go`: the guide.
- Field that nothing fills yet: `Joined.Back`. The new index is `idx_waitlist_entries_leave_key` (`piece_test.go`); the `schema-*.txt` get it too.
- One that was with the mail server as an install was killed is not sent again, also not once its claim is over.
