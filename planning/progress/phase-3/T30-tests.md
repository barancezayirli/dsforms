# T30 · tests stage

The commit with `Tests: T30`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one at a time (a stub ends the whole run). Gone over against a rough build that makes them green, and wrong ones of it.

| Item | Tests |
|---|---|
| R22, AC38, AC39 in the main database: who may, what goes, the same address again, at the same moment | `internal/service/deleting_test.go`, two rows in `failing_test.go` |
| AC39: every column that names a person is decided | `ofAPerson` and `ofNobody` in `internal/service/deleting_test.go` |
| AC38: the question, wrong passwords, only owner, two owners, pressed twice, clicks elsewhere, in no organization, an install | `hosted_deleting_test.go`, a row in `hosted_slowed_test.go` |
| AC39: nothing works, nobody learns, the forms, what was left undone, a fault at each query, signing up again, a file being made, after the night | `hosted_deleting_test.go` |
| `account.delete` in a browser, with and without a script, every width and look | `e2e/account-delete.spec.ts` |

Green from the start, and they stay so: `TestAnInstallDeletesNoOwnAccount`, `TestEveryColumnThatNamesAPersonIsDecided`. `TestAFileIsMadeForTheOwnersWhoAreLeft` needs the page of T28 too.

## For the builder

- Stubs: `service.Main.DeleteAccount(u)` (`u` as `CheckPassword` gave it) and `OnlyOwnerOf(userID)`. `access.DeleteUser` keeps the last account, so it is not the way.
- Addresses: `GET` and `POST /admin/account/delete`, below an organization and at the root for whoever is in none (`leadOn`); field `password`. The page after it: `GET /account/deleted`. The button on the page of the account and on "Name your organization" is a link to the question, which works without a script.
- Easy to get wrong: a second press whose sign-in was checked just before the account went. It finds no account at the password (not "wrong password") or no member at the front door (not "not found"): it is the end, or the sign-in.
- The answer waits for no organization's file: their addresses come off the forms behind it (`SettleLeavers`), and at night.
- `oauth_looks` has no foreign key, and `notice_addresses` of organizations they are not in no trigger: both go in the same write.
- A new template needs its rows in `visit_test.go` and `internal/handler/templates_test.go`; the states go on `e2e/support/service-pages.ts` and `hosted.ts`, and `account.delete` then leaves `notHere`.

## My choices

- The next click of another tab or device is answered as to anybody signed out; the browser that deleted lands on the page that says so.
- In no organization the question says only that it can't be undone. Several are named as "A, B and C".
- An only owner is refused before the password, right or wrong alike, and no try is counted.
- A password changed since it was checked deletes nothing.
- A yes that the address gave another organization ends too. An invite to it stays, for whoever signs up with it.
- `organizations.made_by` and `exports.user_id` keep an id that leads to nobody; why stands in `ofAPerson`.
- The question does not name the forms that will write to nobody.

## For T29

The page for an only owner says nothing of deleting the organization, and a test holds that. T29 takes "delete the organization" out of `saysNone` in `TestTheOnlyOwnerIsToldWhatToDoFirst`, asks there for the link, and tries the way: delete it, come back, delete the account.
T21: its new columns go into the two lists.
