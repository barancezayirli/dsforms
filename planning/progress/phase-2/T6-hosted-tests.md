# T6 · tests of its last case: the guard is handed over

The newest commit with `Tests: T6`, all in `hosted_webhook_test.go`. Red: `tdd.sh red -- go test . -run '<name>$'`.

| What | Test | Now |
|---|---|---|
| a message, "Not spam" (one, picked) and the test button; three formats; loopback, private, a name, a range of `cfg.Hosted.Own` → nothing connects, one sentence, stored, thanked; a public address is delivered | TestEveryWebhookOfTheServiceIsGuarded | red; waits a minute for the log until the build |
| the program that is started | TestTheServiceThatIsStartedSendsNothingInside | red: 6 connections |
| who keeps a sender, who makes one, who calls out over HTTP: read from the code | TestWhoeverSendsAWebhookIsKnown | red: `hosted.go:61`, `hostedDeps` |
| ORG-AC29: an install delivers at home | TestAnInstallThatIsStartedSendsToAProgramAtHome | green; red in the copy with a guarded install |

A rough build in a throwaway copy turned all green, and the whole root package with it. Without `Own`, with its first range alone, and with an install's sender, a test failed each time.

## For the builder

- Stub: the field `hostedDeps.guard webhook.Guard`, which nothing reads yet.
- `newDoor` sets `guard.Own` from `cfg.Hosted.Own`, makes the one `webhook.NewGuardedSender`, and keeps it in `hosting`. The field `hostedDeps.webhook` goes, and `serveHosted` gives none: so no door has a sender without a guard, and the tests see the addresses as they were set.
- No tool of an agent sends a webhook. One that does later keeps a sender, and the third test asks for its way.
