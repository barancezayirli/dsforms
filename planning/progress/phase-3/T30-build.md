# T30 · build stage

Commits: the write in `internal/service` and `access`; then the pages and what runs behind them.

## Red, and why

| Test | What it is |
|---|---|
| `look_test.go:468` `shared` | wants `"delete-account"`: one question two pages ask (`templates/delete_fields.html`), as its comment has it |
| `layout_test`, `own_file_test`, `question_test`, `hosted_addresses_test` | the four lines of T28, for its test author (`T28-build.md`) |
| `TestWhoeverIsSignedInJoins` | once in a whole run of the root package: a row of `emails_used`, counted behind, appeared between the look and the check. 15 runs alone pass. Not of T30 |

## Left for the screen-builder

Widths, the two looks, `e2e/account-delete.spec.ts`, the states in `e2e/support`, `account.delete` out of `notHere`.

## Decisions

- One write: `service.Main.DeleteAccount` removes what an address said yes to elsewhere and the looks of apps, then `access.DeleteChecked` deletes the user; the triggers take them out of each organization and refuse an only owner.
- Addresses come off the forms in `hosted.Background.Left`, and at night (`SettleLeavers`, as for whoever leaves). Nothing is sent to them meanwhile: they are no member and have no yes.
- A deleted account at the front door (`hosted.go` `members`) goes to the sign-in, not "not found".
- A second press finds no account at the password and is led to the page that says it is gone.
- The question is a page in place of the cards of the account, not a box over it; the only owner gets one card for each organization, with "Make someone else an owner" and no word of deleting it (T29).
