# T9 · tests stage

One commit with `Tests: T9`. Driver: `hosted_people_test.go` on T5's `hosted` and T7's browser. Red: `tdd.sh red -- go test . -run '^<name>$'`, one name at a time until the stubs are gone, since one that panics ends the run; the same in `./internal/service`, `./internal/store`, `./internal/hosted`; `make e2e E2E_ARGS=organizations.spec.ts`.

| Criterion | Tests |
|---|---|
| ORG-AC8 names, first organization, the page for each role | service: `name_test.go`; `hosted_organizations_test.go`: TestWhoeverIsInNoneNamesTheirFirst, TestANameIsRefusedAtItsField, TestTheOrganizationsPageForEachRole |
| ORG-AC10 the menu, two tabs, an old link, the way in | TestTheMenuHasEveryOrganizationOfAPerson, TestTwoTabsAreInTwoOrganizations, TestWhoeverIsOutOfTheOneUsedLastIsLedToAnother, TestAnAppsQuestionComesBackAfterTheSignIn (green now, and has to stay) |
| ORG-AC11 invites: sent, slowed, refused, replaced, not sent | `hosted_members_test.go`; `internal/hosted/people_test.go`; service: `places_test.go` (the last place, two at once) |
| ORG-AC11 the page of an invite | `hosted_accept_test.go`; service: `accept_test.go`; its forms join `formsOfLinks` and `ownPosts` |
| ORG-AC12, AC13 who may do what, the last owner, two at once | service: `may_test.go`, `together_test.go`; TestChangingARole, TestTwoOwnersLeaveAtOnce; the new routes in `theTable` |
| ORG-AC13 a program that ended before the database was made | TestAnOrganizationWithoutItsDatabaseIsMended, TestADatabaseThatCanNotBeMadeIsNoOrganizationTwice |
| ORG-AC14 the address goes off the forms | service: `leaving_test.go`; store: `telling_test.go`; TestRemovingSomebody, `hosted_leaving_test.go`, TestTheFormsStopWhenTheyCanNotBeWrittenAtOnce |
| ORG-AC35 a second free one; people and places | TestASecondFreeOneIsRefusedWithAReason, TestAFullOrganizationInvitesNobody, TestJoiningAFullOrganization |
| ORG-AC9 another's person or invite | TestWhatIsAnothersIsNotThere walks the addresses of an organization too, and compares the main database |
| ORG-AC29 an install | TestAnInstallHasNoOrganizations (green now, and has to stay), `T2-same.go` |
| each drawn state, no script, keyboard, names of many kinds | `e2e/organizations.spec.ts` |

A rough build in a throwaway copy turned these green, but for the looks of its pages, which it did not draw. Each of 57 lines broken there was noticed in the end, some only after a test was made to ask for more.
Green now, and only of use once the addresses are there: TestEachRoleAtEveryAddress, TestAPageOffersWhatARoleMayDo. TestEveryRouteSaysWhoMayUseIt is the red one that asks for them.

## For later tasks
T11: only that the sign-in keeps an app's question is asked. T12: a place of an invite that was taken back is free at once. T13: the nightly round calls `SettleLeavers`. T14: the letter. T16: every state is in one spec.

## The fix round
The five picks of the first round were taken. No stubs. Red: `go test` of `./internal/service`, `./internal/hosted`, `./internal/handler`, `.`; `make e2e E2E_ARGS=organizations.spec.ts`. A rough look in a throwaway copy turned the browser tests green; each of its lines was then broken and noticed.

| Point | Tests |
|---|---|
| S1 | service `before_test.go`; hosted `again_test.go`: TestTheFormsStopAtEveryAddressOfWhoeverIsOut |
| style | `hosted_look_test.go`; the guards read `static/hosted.css` at the end of the others |
| L1, L2, L4, Q2 | `e2e/organizations.spec.ts`; the initial of an invite, L3, L5, M1, M2, M4: `again_test.go` |
| L6, I1, M3 | `letters_test.go`, service `emails_test.go`; `then` of the hosted driver finds an email in a sentence that is not set apart |
| C2 | hosted `kept_test.go`: every cookie's fields, every link's shape, the invite that a form named |
| C1 | hosted `tabs_test.go` (`keptInvites`, and `meanwhile`, how its sentence begins) |
| I2, M5 | TestWhateverEndsASessionEmptiesTheBrowser; handler `given_test.go` |
| R | green now, and seen to fail with their line broken: TestARefusedInviteUsesUpNothing, TestAFullOrganizationUsesUpNoInvite, TestNoInviteLeadsToWhereOneIsAlready, TestTheBrowserForgetsAnInviteThatWasAnswered, TestAnInviteIsSentAgainOverThePlan; red: TestAnInviteThatEndsWhileTheAccountIsMade |

- The new table joins the list of TestTheMainDatabaseHasNoTableForMessages, and a new method that of `failing_test.go`.
- In the menu an entry has a `.person-face` with its initial; the list is in a box of its own beside `summary`.
- Remove and Take back of whoever or whatever is not there lead to the members' page as done, for any id; "Send again" and a role stay 404, and so does Leave for whoever is out before the request comes.
