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

## Screens

The question is a box over the page of the account, as drawn; this replaces the last of the decisions above.

- One part for it and for T29's: `question` with `Over` in `templates/parts.html` opens the box; the caller writes the heading (`over-title`), the words, a form or links, one marked `data-drawer-close`, and `</dialog>`.
- At its own address the server sends it open, with the card it was asked from behind it, not reachable (`PageData.Behind`). The link has `data-drawer`: the script lays the same box over the whole page. `question.js` makes either one modal: the keyboard stays inside, Escape is "Cancel".
- An only owner of several: one box, each organization with its own "Open members", one "Close".
- On the bare page the box lies over an empty veil; that page loads the scripts only for the question.

For the test author:

| Test | What it wants |
|---|---|
| `pages.spec.ts` T2-AC3, `no-script.spec.ts` GRD-AC35, `organizations.spec.ts` "the whole way through" | T28's: the data addresses on the lists |
| `TestAFewOrganizationsAreAskedAtOnce` | fails on this computer under load, also on an unchanged copy of the branch before the screens |

Lists changed here: `shared` in `look_test.go`, and `e2e/support/hosted.ts`, `service-pages.ts`, `every-service-page.spec.ts`.

## Findings

What the findings of the review changed (1ad1eb52, d9b1704a).

- A restore: `service.PutBack.Known` is what the organization knows, `store.Replacement.Known` takes off the rest, in the
  one write with the copy, and `Replacement.Off` is the number the command says. A restore that was cut off after its
  copy was in place has taken them off already, and the run that ends it says no number.
- An address on a form that can't be read as one stays as it is: nothing is sent to it.
- `Background.Left` takes turns through `leaving`, and `behindAtOnce` is `Turns + 6`.
- The question: `Accounts.sayWhatStops` asks each organization through `Options.Open`, five seconds for all of them
  together, with `formsTelling` and `willStop`, which leaving an organization uses too.
- `docs/hosted.md` says what a copy of the whole service and a copy of one organization bring back.
- The bare page: `DeleteQuestion.Bare` has "delete-account" without the box, on the sheet of the bare page, with no
  script. The password has the focus by `autofocus`. No test says so: it was looked at in light and dark, 320 and 1280
  wide.
- The notify address: `sender.OneAddress(typed, install)` is the one check, which `service.ReadEmail` asks too.
  `checkAddress` (internal/handler/forms.go) keeps a stored value that comes back unchanged, and `addressType` says
  when the field is a text field.
