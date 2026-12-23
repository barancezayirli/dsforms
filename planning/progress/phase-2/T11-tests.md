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

- The field for the organization is yours to name. Bare pages load no `app.js`, so the change of the choice needs its script there.
- `background_test.go` counts goroutines that catch nothing, with why. A new one goes through `safe.Do`.

## The fix round

| Point | Tests |
|---|---|
| S1, R4, R6e: a mark | `hosted_marked_test.go`: every page, file and tool as each role; another email; the old address with somebody else; who has left. `internal/store/marks_test.go`: one function of the pages reads the reasons, and one of the tools |
| S2, R1, R2, R6a, R6d | `internal/access/shared_apps_test.go`, `shared_many_test.go`; `internal/ratelimit/place_test.go`; `hosted_places_test.go`, `hosted_many_test.go`; TestAnAppIsLookedAtAsLongAsItsPageCanBeAnswered |
| S3 to S5, S7 | `internal/handler/limits_agents_test.go`, `hosted_agents_plan_test.go`; `e2e/agents.spec.ts`, `e2e/accounts.spec.ts`; an install's page: `internal/handler/testdata/consent.html`, of before the phase |
| R3, R5, R6b, R6c, R6f | TestWhatAnAppAsksForIsItsOwn, TestAPlanThatCanNotBeReadLetsNoAgentIn, TestNothingIsDoneAtATimeThatNobodyNamed, TestTheAccessOfAnAppIsNoToken |

- Stubs: `ratelimit.Place`, `access.LetGo`. `RegisterFrom` takes `all`, `LookedAt` a person; neither uses it yet. `ErrManyApps` and `ErrManyTokens` are said by nothing yet.
- A new table goes into `access.Tables`. The reasons come to a page from one reader that has the store itself, so that no store of a page lists `SubmissionSignals`, but for "Report" and the letter of an install.
- Whose mark it is after they have left: "marked by an agent of someone who has left". A connected app counts until it is disconnected. An exchange that would be one too many is an OAuth error of the 400s. An address that can't be read is one place with every other such.

## For later tasks

- T9, at the merge: from "Name your organization" back to the app's question, to the end. Here the question is only seen to be kept.
- `h.app`, `h.connected`, `a.in`, `h.sees`, `h.ended`, `h.granted`, `h.agentsIn`; in the browser `appThatAsks`.
