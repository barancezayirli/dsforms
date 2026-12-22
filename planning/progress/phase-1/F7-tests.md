# F7 · tests stage
Commits: the two with `Tests: F7`. Outside tests run the built program with real signals; the driver is stopping_test.go. All were green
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
| 4, 1 | connection_time_test.go `TestHowLongThingsMayTake`: 8 s, 10 s, 2 min, 5 min, no limit for all | red |
| 4 | `TestAConnectionThatAsksForNothingIsEnded`, `TestAPostThatNeverEndsIsNotWaitedFor`, `TestWhatMayTakeLongIsNotCutOff` | red |
| 4, second question | `TestNoPostIsWaitedForForEver`: every post the router lists and a page that isn't there; all but the upload of a backup and /mcp | red |
| 1, first question | `TestASlowServiceHoldsUpNoOther`: a slow mail server or webhook, a new message or two given back | red; a new message with a slow webhook is green, red on a break |
| 5 | `TestAStartThatFailsIsNoGoodEnd`, `TestACommandEndsAsAnyProgramDoes` | green, red on a break |
| 6 | `TestEverythingInTheBackgroundIsCounted`; internal/underway/underway_test.go, 8 tests | red |

Stubs: internal/underway (`Go`, `Every`, `Stopping`, `Stop`, `Wait`), stop.go (`newServer` and the four times), `serverDeps.work`.

## For the builder
- The four times stay strings in package main: the tests link the program with others (-X). `work` is nil in most router tests.
- The line in the log: "1 request, 3 emails, 2 webhooks" on one line, in these words (a "chat notice" counts as a webhook). Zeros are allowed there, not when all is done.
- A message's email and its webhook begin at once, of messages given back together too; each is counted.
- The 5 minutes are for every address, also one that takes no post: net/http reads the rest of a body before it answers on a kept connection.
- `deliver`, the confirmation and the broadcaster log a failure with the address in it: not when the stop is the reason.
- An email that the stop cuts off before the closing dot is no try. After it, it is `Unconfirmed`, recorded before the data is closed.
- `http.Server.Shutdown` waits 5 s for a connection that has not asked anything (browsers open such ones); close those yourself (`ConnState`).
- docs/deployment.md, "Health checks" and what a stop does; AGENTS.md §3 for the new package; `sensitive=` has no stop.go and no internal/underway.
