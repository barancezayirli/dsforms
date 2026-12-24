# T15 · the proof, first half: two organizations never meet

No stubs, no skips. Nearly all hold what is built already, so they are green from the start; each kind was seen to fail in a throwaway copy with one line broken. One is red, see "Found".

| Item | Tests (root) |
|---|---|
| AC9, R6, E1: every route | `hosted_apart_test.go`, TestNoRouteTellsWhetherAnothersIsThere: the route tables of the running program. Another's id and one that never was, in each place where an id stands, in four writings, among one's own, twice, at an old address, at the other's address. The same status, body, headers and cookies, and no row changed. By an owner of one and of both, in ten parts. TestAnothersIsLookedForNoLongerThanNobodys: as many queries for either, none in the other's database |
| AC9, R9: every tool | `hosted_apart_agents_test.go`, TestNoToolTellsWhetherAnothersIsThere: the same over `tools/list`, by a token and by an app |
| Nothing is left out | TestEveryRouteIsCalledInTheProof, TestEveryToolIsCalledInTheProof, TestEveryIDThatAPageSendsIsInTheProof: a route, a tool, an argument or a field that nobody said how to call fails by its name |
| AC9, AC10: alike | `hosted_apart_alike_test.go`, TestEachOfTwoThatAreAlikeShowsItsOwn: the same names, senders, words, rule; every page, file and reading tool, the plan, whose month is full |
| AC10: two tabs | TestWhatIsDoneInOneTabStaysThere: every form that a page sends, of both in turn |
| AC9, AC10, AC24, AC25, E9: what goes out | `hosted_apart_sent_test.go`, TestWhatGoesOutIsOfOneAlone: every email and chat message of a day of both, with the limits at the hour and in the night; also where the plan of one has no emails |
| AC9, AC15, GRD-AC20, GRD-AC21: another form of the same organization | `hosted_apart_forms_test.go`, TestAMessageUnderAnotherFormIsNoneThatEverWas (page, picked list), TestATokenOfOneFormFindsNoOther (every tool): as a message that never was |
| AC9, AC19, E3: one in trouble | `hosted_apart_trouble_test.go`, TestOneNoticesNothingOfTheTroubleOfAnother: missing, no database, being closed, being put back, in two parts each |
| AC9, AC14, E2: removed | TestTheAgentOfWhoeverIsRemovedLearnsNothing has the app and the main database too; the routes were held by TestWhoeverIsRemovedDoesNothingMore |
| AC29: an install | TestAnInstallHasNoAddressOfTheService, from the service's own table |

Gone, as these hold more: TestWhatIsAnothersIsNotThere, TestIDsInAFormAreLookedForInItsOwnOrganization, TestWhatIsAnothersIsNotThereForAnAgent, TestEveryPageStaysInItsOrganization, two lists of addresses of an install.

## Found

- Red: TestACommandBesideTheServerLeavesItsRulesAsTheyAre (`internal/service/open_test.go`). Every command that opens the main database drops and makes all its triggers again, though none is another (`internal/service/schema.go`, `makeRules`; an index is compared by its text and left). Every connection then reads the whole schema anew: pages wait, and one that meets it twice in a row says "something went wrong", in any organization. Nobody sees what is another's by it. Until it is mended, "it is being put back" can fail for that on a busy computer. In a copy that leaves the triggers when they are the same, the whole package passed. After the mend: opening the database changes nothing that is as this version makes it; a trigger with other words is made anew, and one that this version does not know goes.

## Seen to fail

| Where | The broken line | Caught by |
|---|---|---|
| `hosted.go` | a stranger let in; a form sent to the organization used last; the role kept; an app let in by the id alone; a header where an organization is there | NoRouteTells…, OneTab…, WhoeverIsRemoved… |
| `internal/service` | without the organization: ending a token, listing people, invites and memberships, counting forms, a role, putting somebody out; one more query for another's token | NoRouteTells…, AlikeShows…, OneTab…, NoLongerThanNobodys |
| `internal/access`, `internal/mcpserver`, `internal/store`, `internal/hosted` | tokens listed without the organization; a list, a form by its name, a menu kept for all | AlikeShows…, NoRouteTells… |
| `internal/handler`, `internal/mail`, `internal/webhook` | a link without its root, or of the first; a chat address by the name of the form; the form of a message (page, picked list, tools) not looked at | OneTab…, GoesOut…, UnderAnotherForm…, OfOneForm… |
| `internal/hosted`, `internal/service`: limits | the emails that are due of all; what one was told taken for all; the plan or the name of the first for all; members told too; a night that looks at no limit | GoesOut… |
| `internal/orgs`, `routes.go` | one that can't be opened stops all; all wait while one is closed; an install that answers `/signup` | OneNotices…, AnInstall… |

Not caught: `TakeBackInvite` asks for the organization again, after the page found the invite among its own. It stays: it holds where the row is written, for a caller that has only an id. `Main.Tally` is read by tests alone.

## For later tasks

- What goes out by itself later: a step in `theDayOf`, with what a plan may leave out counted apart.
- A new route or tool: a row in `callsOf` or `callsOfTools`, with `<kind>` where an id stands, and `idle` where one's own is answered as none.
