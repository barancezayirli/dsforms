# T39 build

## Done
- Store: `forms.ready_*`, `submissions.sent_key`; a second try of one filled-in form is found inside the write that would store it (`internal/store/waiting.go`), among the messages of the last 24 hours, so that it needs no new index.
- Repeat check: a try with the key and words of one before counts once (`SeenTry`).
- The script says by itself only a needed field that is empty and an address that the browser refuses; all else is the server's.
- `.claude/workflow.conf`: `ready` joins the files with a strict review.
- Visitor page `/f/{id}/form`, `/embed.js`, the section Ready-made form, the choice on a new form, a paragraph in `docs/configuration.md`.
- The page carries only the two icons it shows: the whole sprite has names such as slack-logo.

## Red, and why (none can be met together with a test of T39 or with decision 4)
- `ready_sent_test.go`, the keyword row: the message is held only if the second tries of the one before count.
- `hosted_making_test.go:34` `madeAt` wants `/edit` after a new form, `ready_settings_test.go` wants `/connect`. With `(?:edit|connect|ready)` all that use it pass (tried, not kept).
- `TestAnInstallHasNoPlan`: the drawn line "The rest can wait." matches `aboutLimits`.
- `TestTheLastFormGoesToAColleague`: wants the old fields on a new form; the drawn one has name, email_to, start.

## Red without this task too (same on 0a798d04)
TestEveryPromiseOfAnEmailIsKnown, TestAnInstallKnowsNothingOfLostAddresses, TestAPostMeansTheSameHoweverItIsSent, TestAPageOfAnInstallAsksNoMoreThanItDid, TestAnEmailThatAnOlderVersionKnewWasSentIsNotSentAgain, TestWhatIsSaidOfAnEmailUnderWayAndOnceItIsSettled. gofmt: internal/pay/standing_test.go.

## Watch
`ready.spec.ts` "only its own frame" forbids the text "40" in a message of the frame: a height or a port with it fails by chance.
