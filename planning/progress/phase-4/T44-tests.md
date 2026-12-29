# T44: the tests, before the build

Branch `phase-4/t44-name`, from T42's tests (02658587). Commits with `Tests: T44`: 8dec42f8 (the switch), 980fb5c7 (every place), 501c7f8b (what goes on meanwhile), 4c4eb9c6 (older tests), 4412c528 (browser). The Go tests are red at an assertion, the browser's at the missing address or switch; no stubs. They pass on a throwaway build with a stand-in for T39's form, but for what waits (below).

## Where they are
- `made_with_switch_test.go`, `hosted_made_with_switch_test.go`: AC40. `made_with_later_test.go`: open pages, waiting emails, a sending in the middle, what can't be read, copies.
- `made_with_test.go`: AC41. `visitorsPlaces` is the one table: 13 places, each looked at in six worlds. `TestEveryPlaceForVisitorsAsksTheOnePart` holds it against the addresses opened with `forVisitors`, the templates with `NoIcon` and the functions that make a letter. A place that is added is named until it stands in the table.
- `e2e/name.spec.ts`, and states in `e2e/support/{pages,service-pages,actions,today,menu}.ts`.

## They wait for
- T39: every row of the ready-made form, `ready-made form` in the browser, and its entries in `callsOf`, `needNoQuestion`, `forVisitors` (not added here; T39's branch has them).
- T41 and T42: thanks pages, the freebie's email (`letter.ForFreebie`) and "See the email".
- Yours, since the shape is: `testdata/schema-*.txt`, `populatedPageData` in `internal/handler/templates_test.go` (`branding.html`), the function that asks `NotInPlan(…, plan.OwnName)` in `limitPlaces().from`.

## GRD-D9, by name
- Stay: `TestTheThankYouPageIsTheVisitorsOwn` (`/success` has no name); `TestTheConfirmationOfASignup`, `TestEachPersonReadsTheirOwnNameAndPlace` and T42's install emails (no switch, so no name); refusal pages in `visitor_pages_test.go`; T39's "no product, no link" (switched off).
- Changed: `TestTheEmailOfAnOrganizationNamesItAndTheForm` (on hosted the name is on, once); `later` in `visit_test.go` ("made with" is built).
- `TestNoPageShowsTheOldName`: its exceptions need `thanks.html` and `public_form.html`.

## Defaults
- `/admin/settings/branding` for both, for owners and admins; `show` = on or off. Install: "Settings" in the menu before Backups. Table `settings` (name, value).
- A form without a page of its own leads to `/f/{form}/thanks`, on an install too; a waitlist to `/success`, without a name.
- "Made with Formward" is plain words in an email, and on a page a link to the repository's public page, new tab, `noreferrer`, underlined (else it fails the accessibility check).
- A freebie's email has E71's name at the top, on or off. With the name off the sender of a hosted email is the organization, at the service's address.
- A ready-made form of nobody has no name on hosted. The switch is not in "Export everything".

## Not drawn
The freebie's email with the name on under E71; thanks after 30 days or with a removed freebie, with the name; a press that is refused; the switch when it can't be read; an admin's tabs without "Data".

## Wrong builds, and what was not run
22 wrong builds, each by name: all are caught.
Whole suites, `-race`, `TestSlow_`, `no-script`, `look` and `every-…page` beyond the new states.
