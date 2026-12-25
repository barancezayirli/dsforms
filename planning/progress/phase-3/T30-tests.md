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
- The question names the forms that will write to nobody, for each organization, in the words of leaving one (see Findings).

## For T29

The page for an only owner says nothing of deleting the organization, and a test holds that. T29 takes "delete the organization" out of `saysNone` in `TestTheOnlyOwnerIsToldWhatToDoFirst`, asks there for the link, and tries the way: delete it, come back, delete the account.
T21: its new columns go into the two lists.

## Findings

| What was found | Tests |
|---|---|
| A restore brings back no address that nobody there knows | `TestAnOrganizationThatIsPutBackHasNoAddressOfTheirs` (`hosted_deleting_test.go`), changed: `TestAnOrganizationPutBackFromACopy`, `TestWhoeverLeftGetsNoEmailOfTheFormsThatComeBack` |
| A copy of the whole service that is put back brings accounts back | none, it is a line in `docs/hosted.md` |
| One free organization, and signing up again | meant; the comment of `TestTheAddressCanSignUpAgain` says so |
| Deleted accounts take one place behind together, and the number counts the exports | `TestDeletedAccountsTakeOnePlaceTogether` (`internal/hosted/left_test.go`), changed: `TestTheUsualNumbers` (16) |
| The question names the forms that will write to nobody | `TestTheQuestionNamesTheFormsThatWriteToThem` |
| A notify address is empty or one address | `notify_address_test.go`: `TestAFormWritesToOneAddressOrToNobody`, `TestAnOldNotifyAddressStopsNoForm`, `TestNobodyIsBlamedForAnOldAddressThatCanNotBeRead` (green, a guard); rows in `forms_test.go` and `settings_test.go`; changed: `TestAFormKeepsItsAddressWithoutTheDotAtTheEnd` and the one before it, `TestAnAddressNoLinkCanGoTo` |

For the builder:

- The command says "2 forms send no email any more", and nothing of it where there is none. For one form it is my pick: "1 form sends no email any more". It counts every form that lost an address in this restore, also the address of somebody who left. It names none.
- Known is: a member's address of now or before, or a row in `notice_addresses` of this organization, asked or yes. A yes to another organization does not count, and whoever left stays off as today.
- An account can be deleted with its addresses still on the forms: the restore takes them off too.
- `Left` waits for its turn in a way that a stop ends; the night does what is left.
- The question asks each organization for itself and waits no longer than a page does. One that can't be opened is left out, also after a wrong password.
- The forms of Boxworks in `internal/cli` write to two addresses from outside. The fixture has their yes now, so what comes back there stays as it was.

`TestWhoeverIsSignedInJoins` compared the database while the news of a waitlist was still being sent and counted. It ends that sender first. With the counting held up it failed each time without this, and never with it.

Left to the merge: `"delete-account"` in `shared` of `look_test.go`. `TestThePartsAreTheOnesOfTheDesign` is red until then.

The notify address, for the builder:

- "Type one email address." stands at the field on both pages, beside every other mistake. No agent's tool and no waitlist takes a notify address.
- The service reads it as at the sign-up (`service.ReadEmail`). An install takes these too: a host without a dot ("ada@mailhost", "root@localhost"), an address in quotes, and a server by its number ("ada@[192.0.2.1]"). It refuses more than one address, and what no mail server could take.
- It is kept without blanks around it and without a name ("Two <a@x.example>" is a@x.example), the domain in small letters, and with the quotes that it needs (`"john doe"@x.example`), so that it reads as itself. `internal/handler` asks nothing of `internal/service`, so the check moves to where both can ask it, such as `internal/sender`; there is one of it, and it is told where it is asked.
- A value that is stored and comes back unchanged stays exactly as it is, also one that would be read otherwise today, such as "Ops <ops@example.com>". Blanks around it make no difference: a field cuts them off.
- The stored form is read only where what was typed would not be kept as it is. When it can't be read, the page says that nothing was saved, and not that the address is wrong. `TestAMistakeIsStillSaidWhenTheDatabaseFails` holds the page of another mistake.
- The field is of the type `email`, also when what was typed is refused. It is a text field with `inputmode="email"` only for a value from before that is no address, and for a kept one that a browser's own check stops, which would let nobody save the form: in quotes, a server by its number, "иван@почта.example".
