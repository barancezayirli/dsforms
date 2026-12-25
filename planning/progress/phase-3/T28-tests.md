# T28 · tests stage

The commit with `Tests: T28`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one at a time (a stub ends the whole run). Gone over against a rough build that makes them green, and wrong ones of it.

| Item | Tests |
|---|---|
| AC34: what is in the file, waits, other organizations, secrets, names, cells, one moment, faults | `internal/takeout/content_test.go`, `names_test.go`, `moment_test.go` |
| AC34: a new table or column is decided | `internal/takeout/guard_test.go` |
| AC33: the states, two owners, two at a time, the old file, a fault, a stop, a kill | `hosted_export_test.go` |
| AC35: seven days, the night, a copy, who may have it | `hosted_export_test.go`; `roles_routes_test.go`, `hosted_apart_test.go`, `internal/roles` |
| AC41: the email | `internal/hosted/export_mail_test.go`; light and dark as every letter (`internal/letter`) |
| AC33 in a browser, every width and look | `e2e/export.spec.ts` |

## What is in the file

- Always: `about.txt`, `forms.csv`, `waitlists.csv`, `rules.csv`, `members.csv`, `sent.csv` (emails to waitlists), `sent-to.csv` (each person of those). For each form `messages/<name>.csv` and `held/<name>.csv`, for each waitlist `people/<name>.csv`; the lists name the file of each. Columns: `columns` in `takeout_test.go`. UTF-8 with its mark, or a spreadsheet shows other letters.
- Numbers alone: what waits, and held ones over the plan.
- Not in it: webhook addresses (only "set"), passwords, tokens, connected apps, links, invites, former addresses, the plan and its counts, which other organizations somebody is in. `about.txt` says the first four. Each column and why: `guard_test.go`.

## For the builder

- Stubs: `takeout.Write`, `Accounts.exportReady`, `roles.TakeAll` (in no list yet), `hostedDeps.takeOut` and `.room` (nil: `takeout.Write`, the system). `ctx` ends at a stop.
- Addresses: `GET` and `POST /admin/organization/data`, `GET /admin/organization/data/file`. The email leads to the page.
- Table `exports`: id, organization_id, user_id, asked_at, state (making, ready, failed), name, size, until; what else it needs has a default. Files in `HOSTED_DIR/exports/`, 0600 in 0700.
- A transaction of the store takes the turn to write (`_txlock=immediate`): read the file in a read-only one, or visitors wait. `service.Main.Now` is nil in the program.
- "This page is for owners and admins" is wrong for an admin here: "for owners".
- The CSV guard is `csvSafe` in `internal/handler`: share it, no second one. `humanBytes` too.
- A new template needs its rows in `visit_test.go` and `internal/handler/templates_test.go`. The states go on `e2e/support/service-pages.ts`, and `org.export` then leaves `notHere`.
- `planning/specs/organizations.md` §5a needs the line of `TakeAll`.

## My choices

- "Prepare a new one" beside "Download": not drawn, and an old file could not be replaced without it. A new one that fails leaves the old one.
- The first who asks gets the email, and both pages name them. Whoever is no owner by then gets none, nor does anybody else. No email about a failure.
- The last day is a whole one, in UTC. An old link leads to the page.
- A copy of the service may have the rows of `exports`, never the files.
- A cut-off file is made anew once or said to have stopped, never a third time.
- The text says "waitlist and rule", as there are no tags yet; the admin's line leaves out deleting (T29). No refresh by itself while it is made.

## The findings of the strict review

Red but where said. Each was made green by a rough mend in a copy, and one fault at a time in that mend was caught.

| Finding | Test |
|---|---|
| 1 | `TestNoColumnIsLostHoweverManyNamesThereAre` (`internal/handler`): the rule of before written once more. `TestNamesWithoutEndAreNotHeld` (`internal/takeout`), green: what is in use while the file is made. It replaces the test in `internal/sheet` that looked into `Columns` |
| 2 | `TestAFileInNobodysHandIsNotForEver`; `TestAFileInSomebodysHandNeverCountsAsStopped`, green: it catches a mend that asks "in a hand?" at another moment than it reads the row. It is in a hand before others can see the row, and until the row says ready |
| 3 | `TestNobodyIsPromisedAnEmailThatDoesNotCome` |
| 4 | `TestTheMessagesAreNotWrittenOnceMoreToSortThem`: the bytes in files without a name, at every row that is read. Sign-ups are asked too: the count of their positions carries their text in the same way |
| 5 | `TestTwoFilesDoNotCountOnTheSameRoom`; `TestWhatIsWrittenIsNotAskedForAgain`, green |
| 6 | `TestAPageForOwnersSaysWhatOnlyTheyDo`: page and deed in the same words, for each action of owners alone |
| 7 | `TestTheEmailThatAKillCutOffGoesOutAfterTheStart` (none to an admin by then, nor after the last day), `TestAnEmailThatMayHaveArrivedIsSentOnceMoreAtMost`; `TestAnEmailThatWentOutIsNotSentAgain`, green |
| 8 | `TestAStopHalfwayIsNotForEver`: four stops, two kills, and both mixed |
| 9 | `steps.write` holds `store.ReadWhole` open in every test |
| 10, 11 | `names_test.go`. `same_test.go` is gone; `same.go` and `folds.txt` go with the build. A name of ours can't be one of Windows' any more, nor can the zip's own, which has the day in it: `reserved` in `names.go` can go |

In a browser: the state of finding 3 is on `support/service-pages.ts` ("being made for one who is no owner any more"), and the walk of `organizations.spec.ts` comes to the Data tab, its file and the admin's line. Both are red until finding 3 is built. "Being made" is no row written by hand any more, which finding 2 takes for one in nobody's hand: `neverEndsItsFile` (`support/hosted.ts`) gives an organization a file without an end. The two addresses are in `ofOrganizations`, not in a group of their own: the walk comes to them, so it is held to them.
