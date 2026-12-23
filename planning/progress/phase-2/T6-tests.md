# T6 · tests stage

One commit with `Tests: T6`. New: `internal/webhook/guard.go` (stub), `guard_test.go`, `webhook_guard_test.go`, and `internal/ownnet`, a network in memory for tests (names, servers, every connection that was begun).
Red: `tdd.sh red -- go test ./internal/webhook -run '<name>$'`, for the pages `go test . -run '<name>$'`. One at a time until the stub is gone: the first panic stops the rest.

| Case of ORG-AC28 | Test | Now |
|---|---|---|
| each kind, both styles, wrapped, by a name | TestNoAddressOfAnInsideNetworkIsConnected, TestOnlyAPublicAddressIsEverReached (random) | red |
| not drawn too wide | TestThePublicAddressesBesideAnInsideNetworkAreReached | red |
| as one number, in hexadecimal, shortened | TestAnInsideAddressWrittenInAnotherWayIsRefused | red |
| a name with both | TestANameIsRefusedWhenAnyOfItsAddressesIsInside | red |
| public first, private a moment later; the control step | TestWhatIsConnectedIsTheAddressThatWasChecked | red |
| sent on into the inside; no cookie or word goes on | TestARedirectIntoAnInsideNetworkIsRefusedAtThatStep | red |
| the service's own | TestTheServicesOwnAddressIsRefused | red |
| a proxy; an install still uses it | TestAProxyOfTheEnvironmentIsNotUsedByTheGuard | red |
| one sentence, the reason in the log | TestOneSentenceForWhateverWentWrong; root: TestAHostedWebhookTestSaysOneSentenceForEveryFailure | red |
| stored, and thanked | root: TestAVisitorIsThankedWhenTheWebhookIsRefused | red |
| delivered as before | TestAPublicAddressGetsItsMessageAsBefore, TestADeadAddressOfANameDoesNotCostTheMessage, TestAConnectionIsStillMadeToTheNameThatWasTyped | red |
| at once, late, the real dialer | TestEachMessageIsJudgedByItself, TestALookupThatDoesNotEndIsGivenUpInTime, TestTheSystemsOwnDialerIsGuardedToo | red |
| ORG-AC29: an install | TestAnInstallsWebhookIsNotGuarded | green; red in the copy with a guarded `NewSender` |

A rough build in a throwaway copy turned all green, and `go test ./...` too. Of the lines broken there one by one, each range among them, one went unnoticed: the default `Connect` without the dialer's step, where the check of the lookup already refuses.

## For the builder

- Stub: `NewGuardedSender(g Guard) *Sender`. `Guard{Own, Lookup, Connect}`; nil is the system's. Look a name up once, refuse it if any address is inside, then `Connect` to those addresses with a `net.Dialer` whose `Control` judges again: a test has the connection end elsewhere.
- `net/http` gives a dial no deadline of the client: without a time limit of its own for each address, a dead one eats all 5 seconds.
- The sender writes the reason itself, one line for each failure. Name the form's id in it. The handlers stay as they are.
- `Lookup` may give an old address as `::ffff:…`: that one is public. NAT64, 6to4 and the protocol ranges inside 2001::/23 are left open (`undecided`), but never when they wrap an inside or own address.
- The ranges and their registries stand above `inside` in `guard_test.go`. 168.63.129.16 is a public number that leads inside at one provider.

Later, a commit of its own once T5 is merged: the line in `hosted.go` that hands the guard over, and its test with the built program: a hosted form names 127.0.0.1 → refused, a listener there got nothing; the same program without `HOSTED_DIR` delivers.

Looked for, other calls to an address that a stranger chose: none. `webhook.go` has the only HTTP client that ships. OAuth reads no document of an app (`register.go` ignores `jwks`), a redirect is followed by the browser alone, and mail goes to the server of the settings.

## Questions, with my pick

1. Every failure gives the one sentence, 301, 500, a bad certificate and circles too, not only the five of the epic. Pick: yes (R17).
2. `Own` empty: T5's line refuses to start hosted without it. Pick: yes, a setting of the service; with a proxy in front it is the proxy's public addresses, which is where a form's name leads.
