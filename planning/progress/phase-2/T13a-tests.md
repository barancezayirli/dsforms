# T13, first half · tests stage

The commit with `Tests: T13`. Backup and `org restore` (AC31) are the second half. Stubs, bodies `panic("todo")`: `internal/hosted/background.go`, `internal/service/background.go`, `internal/broadcaster/turns.go`, the fields `Worker.Turns` and `door.behind` (nil until the build). No skips.
Red: `tdd.sh red -- go test <package> -run '^Name$'`, each of the 53 alone. A rough build in a throwaway copy made all green; each of 33 lines broken in it on purpose turned a test red, but for one that only orders the notices and two that were there twice. Red until the build too: five tests of `internal/service` that ask every method or name every table.

| Item | Tests, in `internal/hosted` where no other is named |
|---|---|
| The round: AC20, AC23, AC27, D4, E9, E11, E12 | `round_test.go`: everyone in turn, whoever nobody opened; let in before deleted; a month and not a day less; the days of the plan; tallies of all months it touched; addresses without a form; what can't be read deletes and lets in nothing; one that fails or panics; the log by id, with no word of anybody; two at once; 03:30 UTC and after a start |
| Gives way, stops: AC30, E13 | TestTheRoundGivesWay (no write over 100 rows), TestAStopInTheMiddleOfARound |
| More room: AC20 | `letting_in_test.go`: by plan, exception, and the plan of many; within a minute; a change that failed stays noted; new ones at the same moment |
| Notices: AC20, D3 | `letting_in_test.go`: where the form says now, each way on its own, none where the plan has none, an end to trying; root: TestTheChatIsToldOnce… |
| Emails to waitlists: AC30 | `waitlist_mail_test.go`: only who has one due is opened; the note before the queue, and until it went; many under the number open; one with thousands holds up no other. `internal/broadcaster/turns_test.go`: fair turns, so many at once, a stop |
| Killed at each step: E4 | `killed_test.go`: one run, the files copied before each step that follows a write or a notice; the next start goes on with each copy |
| The notes: AC27, AC30 | `internal/service/background_test.go`, and its `failing_test.go`: a change and its note are one write |
| The whole program: AC28, E13 | `hosted_background_test.go`: the wiring, and the built program's own round; TestEveryWebhookOfTheServiceIsGuarded goes the way of the round too |

## For the builder

- Tables of the main database: `rounds`, `to_look_at`, `mail_due`. A change is noted in the write of PutOnPlan, SetException, EndException and SetPlan (everyone on that plan). `LookedAt` and `MailSent` take away the note they were given, not a later one.
- Only `serveHosted` calls `Start`. `StartSender` takes the place of `worker.Start` for an organization, `Queue` stands around `BroadcastToWaitlist`. `Turns` waits on channels: the tests' clock stands still at a mutex.
- What is owed is a mark for each way, in the organization's file; an install's stays empty. The lists of `store` tests that name every column and method get it with a `Test change:` line. A claim that ends by itself keeps the round, a page and a second program from telling one twice.
- `ReleaseWaiting`, `DropWaiting`, `DropHeld` and the purge work in pieces of 100. Held ones without days of their own go by the measure of `quarantineRetention`, in one place.
- An error of a mail server has the address in it; the round's log takes none of it.
- What is allowed comes from the `Limits` of `internal/hosted/limits.go`, or TestOnlyWhoeverMakesTheProgramSaysTheLimits is red.
- The first round opens everyone, so what an organization had left to send before goes out then.
- `AGENTS.md` §3: `hosted` gets `orgs` and `broadcaster`. T9 and T14 add their work as one `Nightly`.

## Questions, with my pick

1. A notice that fails is tried by later rounds, and given up. Pick: 3 times, as emails to a waitlist. The tests want at least 2, and an end.
2. More room by `plan set` lets in for everyone on that plan. Pick: yes.
3. A confirmation goes by the plan's waitlist emails, a notice by its notices; what a plan without them left out is not sent later. Pick: yes.
4. The chat is told once on an install too, for there is one way through the code. Pick: yes.
5. A round in which an organization failed was whole, one cut short by a stop was not. Pick: yes.
6. Killed between handing a notice over and noting it, nobody knows: it goes out once more. An email to a waitlist does not, as ever, and is shown as unsure.
