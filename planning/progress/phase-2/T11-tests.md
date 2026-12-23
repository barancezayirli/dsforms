# T11 · tests stage

The commit with `Tests: T11`. Stubs: `access.RegisterFrom`, `access.LookedAt` (`internal/access/shared_apps.go`); `(*service.Main).TokensFor`, `EndToken`, `EndApp` (`internal/service/tokens.go`). No skips. Red: `tdd.sh red -- go test <package> -run '^Name$'`. A rough build in a throwaway copy made every one green; the tests that are green today were each seen to fail there.

| Item | Tests (root unless named) |
|---|---|
| AC15, R16: letting an app in | `hosted_approve_test.go`: the one used last, a single one, none, an answer for another, one that is not hers, removed at each step, two connections, "Don't allow", names, trouble, a database that can't be opened. `hosted_apps_test.go`: the addresses an app is given |
| R9: by the role of now | TestAnAppIsOfferedWhatARoleMayDoThere, TestATokenIsOfferedWhatARoleMayDo, TestWhoeverMayHaveNoTokenLetsNoAppIn |
| AC15, R7: whose tokens | `hosted_tokens_test.go`; `internal/service/tokens_test.go`: who sees, who ends, the role read in the write that ends |
| E16: many at once | TestATokenJustMadeIsNotLost…; `hosted_apps_rush_test.go`; `internal/access/shared_apps_test.go`: a number for each place, the oldest first; one that is looked at stays as long as it can be allowed, and a place of such alone takes no more |
| AC26: a plan without agents | `hosted_agents_plan_test.go` |
| E7, E8 | TestAnAppIsToldWhatATokenIsTold |
| E1: the other organization | TestWhatIsAnothersIsNotThereForAnAgent: every tool, by a token and an app of somebody in both |
| AC12: who marked it | `hosted_marked_test.go` |
| What breaks | `internal/mcpserver/broken_test.go` (each tool), `internal/underway/broken_test.go`, `background_test.go` (each goroutine of the source) |
| AC29, R18: an install | TestAnInstall…, TestTheTokensOfAnInstallAreAsBefore, TestWithoutApps…, TestAnInstallsFileHasNoPlaces |
| In a browser | `e2e/agents.spec.ts`: one and several, with and without JavaScript, by keyboard, long names, no agents in the plan; light and dark, 320 and 1280 |

## For the build

- The choice is a `<select>` labelled "Organization"; "Show its forms" is a button of the same form. The field for the organization is yours to name. Bare pages load no `app.js`, so the change of the choice needs its script there.
- `question_test.go` wants a line in `needNoQuestion` for "Show its forms". What both pages use of the plan box is a part, in `parts.html`.
- `layout_test.go`: whatever names `internal/service` stands in `hosted.go` or a package of the service, and no handler takes a value of `internal/access`. New files of handlers go into `sensitive=`.
- `/oauth/register` and `/oauth/token` go into `sentByOthers`. Registering has a limit of its own: the crowd's own place still fetches, renews and asks.
- Words that only the service says on `oauth_consent.html` and `tokens.html` go into `onlyOnTheService.partsOf` (`e2e/support/hosted.ts`).
- `ErrPlaceFull` is answered as somebody who registers too often is; how is not tested. `LookedAt` is given `oauth.ConsentTTL` from now.
- "Don't allow" stays on the page without agents.
- A tool is run beside its request by the library (v1.8.0): what catches a panic stands in a receiving middleware, and logs the tool's name, not what was thrown.
- `background_test.go` counts goroutines that catch nothing, with why. A new one goes through `safe.Do`.

## For later tasks

- T9, at the merge: from "Name your organization" back to the app's question, to the end. Here the question is only seen to be kept.
- `h.app`, `h.connected`, `a.in`, `h.sees`, `h.ended`, `h.granted`, `h.agentsIn`; in the browser `appThatAsks`.
