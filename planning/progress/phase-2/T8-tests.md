# T8 · tests stage

The commit with `Tests: T8`. Stubs: `internal/roles`, `Base.Can`, `PageData.Can`, `mcpserver.ActionOf`, `actionOf` in `routes.go`. All tests passed against a rough build outside the repository, and were seen to fail with some 30 lines of it broken.

| Item | Tests (root unless named) |
|---|---|
| AC12, R7: the table | `internal/roles`: §5a word for word, nobody may do nothing, an install everything. `roles_routes_test.go`: every route of an install, an organization and the front door names its action or why it needs none |
| AC12: each role, for real | `TestEachRoleAtEveryAddress`: every route with what an owner's pages offer there, done or refused with nothing changed. `TestAPageOffersWhatARoleMayDo`: each link and button, both ways. `TestOfSeveralPicked…`: the quarantine's one form |
| AC12: what is said | `roles_pages_test.go`: role.no.page, role.no.action, names as typed, the page it came from. `e2e/roles.spec.ts`: both states, light and dark, 320 and 1280, with and without a script |
| R9, agents | `roles_agents_test.go`, `internal/mcpserver/roles_test.go`: every tool for each role, the role of now with the same token, a role gives no scope |
| AC14, E2 | `TestWhoeverIsRemovedDoesNothingMore`, `TestTheAgentOfWhoeverIsRemovedLearnsNothing`, `TestARoleHoldsFromTheNextRequest` |
| E15 | `TestARoleThatCanNotBeRead`: each query of the main database refused in turn |
| AC29, R18 | `TestOnAnInstallEverybodyDoesEverything`: every page, answer and tool, and no word of a role; made without `everyone` it allows nothing |

Green at once: `TestTheAgentOfWhoeverIsRemovedLearnsNothing`, `TestEveryActionStandsInTheTable`, `TestARoleGivesNoScope`. Each was seen to fail in the copy.

## For the build

- `actionOf` gets the handler that `chi.Walk` gives, so a route carries its action in its handler's type; behind `r.With(…)` Walk gives the handler itself. The routes of `OAuthHandler.Mount` need theirs too. Registering through a type whose `Get` and `Post` ask for an action makes a forgotten one a compile error; keep the spelling `.Post("/admin/…", h.Method)`, which `postRoutes` and `e2e/no-script.spec.ts` read.
- `main.go` gives `everyone: roles.Everything()`, `hosted.go` never does. `Shell` sets `PageData.Who`.
- `members` in `hosted.go` puts the role it reads in the request (`roles.With`). `/mcp`: the role of the token's maker, at each call, into `TokenInfo.Extra[RoleKey]`.
- An organization's tools are made once for everybody, one server for each set of scopes, and a test counts them: hide and refuse by role in a middleware (`AddReceivingMiddleware`). A tool that is refused still answers, with who could.
- `list_forms` gives a member's agent no notification address; the cards of the forms neither, and no "no notification address" there.
- The page a refused POST leads to comes from the `Referer`: only within the organization, cleaned, no page that does something, else Home.
- The new template needs its data in `templates_test.go` (two places), `name_test.go` and `visit_test.go`.
- `internal/roles` goes into `sensitive=` of `.claude/workflow.conf` and into AGENTS.md §3; one layout test is red until then. `internal/service` may import it.

## For later tasks

- A new route or tool is in these tests by itself, once a page of an owner leads to it; one that asks for a new action is added to `internal/roles` and its test's table. A route of T7's door says why it asks nothing.
- `h.becomes(who, id, role)`, `h.joins`, `h.acmeKept()`, `offersOf`; in the browser `hosted.becomes(email, 'Acme', 'member')`.
- The actions of T9, T11, T12 and T14 stand in the table already; no page of theirs is tested.

## After the review

- R1, R2 `internal/mcpserver/roles_test.go`; R3, R4 `roles_pages_test.go`, `e2e/roles.spec.ts` (`apart(name)`: the two signs `isolate` puts around a name). Red until the build.
- R5 is green, each seen to fail in a copy: `internal/handler/refusal_test.go`, `TestARefusalLeadsBackToWhereSomebodyWas`, `TestWhoeverIsRemovedWhileTheyAskIsNobody`, `TestWhoCanHelpIsReadOrIsAnError`.
