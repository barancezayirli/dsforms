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

## For the build
- Below `/o/{org}/admin`: GET, POST `/organization` (`name`); POST `/organization/leave`; GET `/members`; GET, POST `/members/invite` (`email`, `role`); POST `/members/{id}/role`, `/members/{id}/remove`, `/members/invites/{id}/again`, `/back`; GET, POST `/organizations/new`. The first one is named at `/admin` and posts to `/admin/organizations/new`. The door: GET `/invite/{secret}` keeps the secret in a cookie and leads to `/invite`, where Join posts.
- Roles: `People` for the members' addresses, `Name` for the name, `Read` for the page, leaving and making one.
- Stubs: service `ReadName` (making and renaming use it), `InvitesTo`, `JoinInvited`, `DeclineInvite`, `JoinAnew`, `Leavers`, `LeaverDone`; `by` of `SetRole` and `RemoveMember` is not read yet; store `FormsTelling`, `StopTelling`; hosted `MayInvite`, `SettleLeavers`.
- What marks an organization whose database is still to be made is yours. A database that somebody opened and that is gone is never made anew, and opening a page never waits for the writer of the main database, so the mark goes later, as `SetLastUsedLater` does.
- `leavers` is the table I had in mind: a rule without a mark would also take off an address that somebody put there on purpose for a person who is no member.
- New templates go into `ofOrganizations.templates` (`e2e/support/hosted.ts`), and other addresses you add into its `pages` and `posts`; the way through all of them is red while the list of templates is empty. What `base.html` says there alone goes into `partsOf`. A sentence in a file of `internal/hosted` belongs to the spec that `sentences` there names.
- These guards ask for a line of yours: question_test, look_test, visit_test (which address shows a template), wiring_test, templates_test and name_test of `internal/handler`.

## For later tasks
T11: only that the sign-in keeps an app's question is asked. T12: a place of an invite that was taken back is free at once. T13: the nightly round calls `SettleLeavers`. T14: the letter. T16: every state is in one spec.

## Questions, with my pick
1. A form writes to one address and a waitlist to none, so there is no list to take somebody off. Pick: compared as one mailbox, a form left with none sends no email, and the page names it.
2. Joining needs a place too: members and the other waiting invites count. Pick: read as it stands, so an organization over its plan lets nobody join until it fits.
3. `no-referrer` hides where a form comes from. Pick: `strict-origin`, as T7 settled.
4. An account that is deleted (phase 3) leaves no mark. Pick: that task notes a leaver for each organization.
5. The words over a second free one. Pick: "You have a free organization already."
