# F7 · tests stage
Commits: those with `Tests: F7`. Outside tests run the built program with real signals; the driver is stopping_test.go. All were green
together on a rough build in a throwaway copy, and 24 breaks of it each turned the test for it red.

| Decided | Test (stop_test.go unless said) | Now |
|---|---|---|
| 1 | `TestAStopWithNothingUnderWay`: SIGTERM and SIGINT, digest on; 0, data file closed | red |
| 1 | `TestAStopFinishesWhatBelongsToStoredMessages`: email, webhook, chat notice, confirmation, three messages given back and recorded | red |
| 1 | `TestARequestUnderWayIsAnsweredDuringAStop`: two messages, a sign-up, an agent, a download; what they begin only then is finished | red |
| 1 | `TestAStopRecordsWhenATokenWasLastUsed`, `TestASecondSignalEndsAStopAtOnce` | red |
| 1, 3 | `TestAStopInTheMiddleOfARush`: "stored" is there after a new start, one email each, no half answer | red |
| 1, 2 | `TestAStopDuringAnEmailToAWaitlist`: with an hour between two emails; the rest after the start, each once | red |
| 2 | `TestAnEmailThatCannotHaveArrivedIsSentAfterTheStart`: with one try allowed | red |
| 1, 2 | `TestAStopDoesNotWaitForEver`: 0, one line with the numbers, no address or text in the log, T13's reason, nothing twice | red |
| 1 | `TestAStopEndsWhileTheDataIsBusy`; email_test.go `TestSlow_ClosingTheAppDoesNotWaitForAMailServer` with the real 8 s | red |
| 3 | `TestAStoppingServerSaysThatItIsNotHealthy`: asked of the routes | red |
| 4, 1 | connection_time_test.go `TestHowLongThingsMayTake`: 8 s, 10 s, 3 min (S7), 5 min, 2 min a piece (S2), 1 s; no limit for all | red |
| 4 | `TestAConnectionThatAsksForNothingIsEnded`, `TestAPostThatNeverEndsIsNotWaitedFor`, `TestWhatMayTakeLongIsNotCutOff` | red |
| 4, second question | `TestNoPostIsWaitedForForEver`: every post the router lists and a page that isn't there; all but the upload of a backup and /mcp | red |
| 1, first question | `TestASlowServiceHoldsUpNoOther`: a slow mail server or webhook, a new message or two given back | red; a new message with a slow webhook is green, red on a break |
| 5 | `TestAStartThatFailsIsNoGoodEnd`, `TestACommandEndsAsAnyProgramDoes` | green, red on a break |
| 6 | `TestEverythingInTheBackgroundIsCounted`; internal/underway/underway_test.go, 8 tests | red |
| S1 | stop_waitlist_test.go: two ends of the program at four points of an email's way, nothing can be written, the page meanwhile and once it is settled, a power cut | red; the last two green, red on a break |
| S2 | `TestAnAnswerThatNobodyReadsIsEnded` (the program); answer_time_test.go: the server on a virtual clock (`testing/synctest`), and how much Linux keeps of an answer, in bytes | green, red on a break |
| S3, S5, S6 | `TestWhatIsStoredInTheLastSecondIsCounted`, `TestAStopDoesNotWaitForWhoAsksNothing`, `TestAStopWhileTheProgramStarts` (held where nobody reads its log) | red; S5 green, red on a break |
| U1 | stop_waitlist_test.go `TestWhileTheDataRefusesWritesNobodyGetsTwo`, `TestAnEmailThatAnOlderVersionKnewWasSentIsNotSentAgain`, `TestSlow_AnEmailTakenWhile…`; T13's N2 test in waitlist_sent_test.go holds the new rule | red |
| U2 | answer_time_linux_test.go (Linux alone); `TestLittleIsKeptForWhoReads`: 512 KB on Linux, 1.4 MB elsewhere | red; green, red without any limit |

Stubs: internal/underway (`Go`, `Every`, `Stopping`, `Stop`, `Wait`), stop.go (`newServer` and the four times), `serverDeps.work`.

## For the builder
- The four times stay strings in package main: the tests link the program with others (-X). `work` is nil in most router tests.
- The line in the log: "1 request, 3 emails, 2 webhooks" on one line, in these words (a "chat notice" counts as a webhook). Zeros are allowed there, not when all is done.
- A message's email and its webhook begin at once, of messages given back together too; each is counted.
- The 5 minutes are for every address, also one that takes no post: net/http reads the rest of a body before it answers on a kept connection.
- `deliver`, the confirmation and the broadcaster log a failure with the address in it: not when the stop is the reason.
- An email that the stop cuts off before the closing dot is no try. After it, it is `Unconfirmed`, recorded before the data is closed.
- `http.Server.Shutdown` waits 5 s for a connection that has not asked anything (browsers open such ones); close those yourself (`ConnState`).
- S1: an email that isn't sent because its row can't be written ends the round with an error or with 0 done; else the worker goes on without a pause.
- S3: what the stop itself cuts off counts as well as what is left after the last wait, also an email begun and cut off in it.
