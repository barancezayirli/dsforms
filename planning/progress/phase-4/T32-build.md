# T32 build: hand-off (not finished)

Done and pushed: store (tables, steps, runs, conversion, copies), internal/steps runner, webhook and
mail doers, handler wiring, hosted rounds with a note per organization (main database, steps_due),
install round in routes.go, AGENTS.md section 3. docs/ name no number of tries for notices.

Green: handler, steps, store, service, mail, webhook; go vet ./...; gofmt.

Red, in this order of work:
1. root: TestAnInstallLogsWhomItCouldNotWriteTo and ...TheWordsOfWhatBreaks (the log line of a new
   message: the install round, Due, can take a message before Message() does, which then logs as
   "quarantine"; say which it was by the run, not by who began it);
   TestAnInstallThatEndsInTheMiddleOfAStep/stopped (a stop does not yet leave the email waiting).
2. internal/cli copy tests (likely the new tables and columns are not decided for a copy).
3. internal/takeout TestEveryTableIsInTheFileOrLeftOutForAReason (steps, runs).
4. internal/hosted: 31 tests failed, and the run hit its 40m limit, before the last fixes (log lines,
   note without blocking, ids of runs). Most are sends by the round or the look: order, taking turns,
   stop, and emails that find no place to be counted. Not run again since. Three of them
   (WhatStripeTakesLong...) were red on the base.
5. root TestSlow_ThreeThousandOrganizationsAreAskedAtOnce failed on a busy computer: not looked into.
6. The store methods that runs replace (OwedMessages, ClaimMessage, Unclaim, SendFailed, OweEmail,
   MarkNotified, MarkChatTold) are still there; only tests call them.

Not run: the gate, fmt-check, mcpserver and the other packages, break-the-code check of tests.
