# T6 · tests of the fix round

The newest commit with `Tests: T6`. Red: `tdd.sh red -- go test ./internal/webhook -run '<name>$'`, one at a time until the stub is gone.

| Finding | Test | Now |
|---|---|---|
| L1 this computer's own addresses, at each connection, a redirect's too | TestAnAddressOfThisComputerIsRefused | red |
| L1 they can't be read | TestNothingIsSentWhileTheComputersAddressesCantBeRead | red |
| L1 where nothing is given, the system's | TestAGuardAsksThisComputerForItsAddresses (`guard_system_test.go`) | red, the stub |
| L2 ranges, mapped ones and bits behind the length | TestARangeOfTheServicesOwnIsRefusedWhole | red for the mapped ones |
| T1 what a server sends after its answer | TestWhatAServerSendsAfterItsAnswerIsNotInTheLog (`kept_test.go`; hosted and an install) | red |
| T1 a connection for each message, on a transport of its own | TestEachMessageHasAConnectionOfItsOwn | red |
| T1 an install's proxy, limit, reasons, silence | TestAProxyOfTheEnvironmentIsNotUsedByTheGuard, "as long as before", TestAnInstallsWebhookIsNotGuarded | green, stay so |
| T2 the system's resolver, each style alone | TestTheSystemsOwnResolverIsGuardedToo | green; red in the copy with "ip4", "ip6" or no lookup |

A rough build in a throwaway copy turned all green, and each of the lines broken there one by one was noticed.

## For the builder

- Stub: `Guard.withSystem()`, which gives each part that is nil the system's (`Lookup` and `Connect` move there, `Here` is `net.InterfaceAddrs`). `NewGuardedSender` has to use it.
- `Guard.Here func() ([]net.Addr, error)`: read at each connection, for the check of the lookup and for the dialer's step. Only the address itself is ours, not the network it is in. One that can't be understood counts as not read.
- The log says "could not be read" for that, not that the address is not public; the person gets the one sentence.
- `Own` is `[]netip.Prefix` already, with the smallest change that compiles. A mapped range has to hold an old address too.
- `NewSender` gets a copy of `http.DefaultTransport` without kept connections; the guarded one the same without proxy.
- T3 is yours: the last line of `T6-build.md`. So is "connections are kept" there, which no longer holds.

## For T5

- The setting refuses what is no range (a zero `netip.Prefix` holds nothing, in silence), and one wrapped in NAT64 or 6to4: the guard refuses such addresses anyway, so the range would do nothing for the old address in it.
- `Own` is never the address of a CDN that others share: their servers would be refused too.
