# T13, first half · tests stage

The commits with `Tests: T13`. Backup and `org restore` (AC31) are the second half. Stubs, bodies `panic("todo")`: `internal/hosted/background.go`, `internal/service/background.go`, `internal/broadcaster/turns.go`, the fields `Worker.Turns` and `door.behind` (nil until the build). No skips. Red: `tdd.sh red -- go test <package> -run '^Name$'`, each of the 53 alone. A rough build in a throwaway copy made all green; each of 33 lines broken in it on purpose turned a test red, but for one that only orders the notices and two that were there twice. Red until the build too: five tests of `internal/service` that ask every method or name every table.

| Item | Tests, in `internal/hosted` where no other is named |
|---|---|
| The round: AC20, AC23, AC27, D4, E9, E11, E12 | `round_test.go`: everyone in turn, whoever nobody opened; let in before deleted; a month and not a day less; the days of the plan; tallies of all months it touched; addresses without a form; what can't be read deletes and lets in nothing; one that fails or panics; the log by id, with no word of anybody; two at once; 03:30 UTC and after a start |
| Gives way, stops: AC30, E13 | TestTheRoundGivesWay (no write over 100 rows), TestAStopInTheMiddleOfARound |
| More room: AC20 | `letting_in_test.go`: by plan, exception, and the plan of many; within a minute; a change that failed stays noted; new ones at the same moment |
| Notices: AC20, D3 | `letting_in_test.go`: where the form says now, each way on its own, none where the plan has none, an end to trying; root: TestTheChatIsToldOnce… |
| Emails to waitlists: AC30 | `waitlist_mail_test.go`: only who has one due is opened; the note before the queue, and until it went; many under the number open; one with thousands holds up no other. `internal/broadcaster/turns_test.go`: fair turns, so many at once, a stop |
| Killed at each step: E4; the notes: AC27, AC30 | `killed_test.go`: one run, the files copied before each step that follows a write or a notice; the next start goes on with each copy. `internal/service/background_test.go`, `failing_test.go`: a change and its note are one write |
| The whole program: AC28, E13 | `hosted_background_test.go`: the wiring, and the built program's own round; TestEveryWebhookOfTheServiceIsGuarded goes the way of the round too |

## For the builder

- Tables of the main database: `rounds`, `to_look_at`, `mail_due`. A change is noted in the write of PutOnPlan, SetException, EndException and SetPlan (everyone on that plan). `LookedAt` and `MailSent` take away the note they were given, not a later one.
- Only `serveHosted` calls `Start`. `StartSender` takes the place of `worker.Start` for an organization, `Queue` stands around `BroadcastToWaitlist`. `Turns` waits on channels: the tests' clock stands still at a mutex.
- What is owed is a mark for each way, in the organization's file; an install's stays empty. A claim that ends by itself keeps the round, a page and a second program from telling one twice.
- `ReleaseWaiting`, `DropWaiting`, `DropHeld` and the purge work in pieces of 100. Held ones without days of their own go by the measure of `quarantineRetention`, in one place.
- What is allowed comes from the `Limits` of `internal/hosted/limits.go`, or TestOnlyWhoeverMakesTheProgramSaysTheLimits is red. T9 and T14 add their work as one `Nightly`.

## Decided
A notice that fails is tried at once and at the next two rounds, then given up and counted in the log. `plan set` lets in for everyone on that plan. What a plan without emails left out is not sent later. The chat is told once on an install too. A round in which an organization failed was whole, one cut short was not. Killed between handing a notice over and noting it, it goes out once more; an email to a waitlist does not, and is shown as unsure.

## The review's fixes: tests, red until the build

| Point | Tests |
|---|---|
| C1 told once, each way | `told_once_test.go`: a person, the look, the round or an install sends for minutes, and each of the others comes; many that take longer than a claim |
| I1 letting in waits for no notice; I2 a clock that jumps | `beside_test.go`; `clock_test.go`, `service/background_test.go` |
| I3, I5 what is in force then | `in_force_test.go` |
| I4 the cost of a piece | `store/piece_test.go`: rows read, questions asked, the plan of each |
| I6 a stop, a kill; I7 how many are open | `cut_test.go`; `orgs/slow_test.go`; `orgs/crowd_test.go`: a visitor beyond the number, at the most, the work behind; root `hosted_full_test.go`: the answer then to a visitor, a member, an agent |
| M2, M4, U | `sending_test.go`; M5, M6: `store/drop_test.go` |

- No mutex may be held while a notice is sent, or the tests' clock stands still. New columns and the index of I4 go into the lists of `store` tests (`schema-*.txt`, `failing_test.go`) with a `Test change:` line.
- M1, no change: no hosted service has run a version before this one. M3, no change: an older program beside the new database leaves no note, and the night finds what it left.
- U: every condition and statement of the changed lines was changed on purpose, on the rough build. What no test notices delays by a minute at most (waking a sender, `freed`, giving a turn back before the note), says a line less in the log when the main database can't be read, or checks a stop that is checked again. After the fix the same was done with all of `orgs.go`, both `owed.go`, `waiting_next.go` and `background.go` from `letIn` to the look: `store/claims_test.go` and more came of it. What is left unnoticed there: a wait of 20 ms (`lookAgain`), a guard that stands twice, and which line a stop leaves in the log.
- Other clean-ups of the hosted service by the clock. A clock far ahead loses: sessions and connected apps (sign in and connect again), accounts whose email was never verified and their links (sign up again), the counts of tries (they begin anew). None is of what a visitor sent, so none is changed.
