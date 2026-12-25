# T29, the build: delete an organization

## Built
- `orgs.Remove`: nobody gets in, who is in it ends first, its database files go.
- `service`: `organizations.leaving_at`; the first step notes it as deleted and deletes all that leads to it
  in one write. `Settle` and `KeepCustomer` refuse one that is leaving, `Standing` answers.
- `hosted`: `Delete`, finished behind, at every start and night. A subscription that Stripe doesn't have is done with.
- Pages: a card on the tab Data, the question (plain, the box is the screen-builder's), `/organization/deleted`.

## Joined with T21 (merged at 68a961ff)
- Ended for being nobody's: only where `WasDeleted` says yes, told once, by `EndForNobody`, which `leftOver`
  calls. Every other unknown one is T21's: told, nothing ended.
- Its note is a row of `second_subscriptions` with no organization. No new table.
- `OrganizationGone` takes the notes of second subscriptions that are paid back and told; unfinished ones stay.

## Lines the tests want (not changed); with them `internal/hosted` passes whole
- `internal/service/removing_test.go`: `fills` writes `NoteSecond` for `id` (names by `mark`, not by the id);
  what is left leaves out `deleted_organizations.id` and `second_subscriptions.organization`;
  `byItsID` gets `"Warned", "Seconds", "WasDeleted"`.
- `internal/hosted/removing_test.go` `leftOf` and `hosted_removing_test.go:450,681`: leave out `deleted_organizations.id`.
- `internal/hosted/removing_test.go` from `TestWhoeverRunsTheServiceIsToldOfAPaymentForNobody` on:
  `s.isGone(0)` is `s.isDeleted(0)`.
- `internal/hosted/look_odd_test.go:769`: `many`, not 0. `:838`: `1+len(tc.deleted)`, not 1.
- `hosted_apart_trouble_test.go`: the `send-link` line (the test author's).

## Red that is T21's
- `Sold` is not in `internal/service/failing_test.go`.
- `hosted_stripe_test.go:73,75`: `...GuardsForms` reads as the old name to `internal/oldname`.
- `TestALookLetsInWhatWaitsAtOnce/night` fails about half the time, also at 68a961ff.
`TestTheOnlyOwnerIsLedToDeletingIt` comes with T30. `e2e/organization-delete.spec.ts` was not run.

## Choices
- A name in the question, the end page and the refusal is not wrapped in isolation marks: the tests read plain.
- The card is on the tab Data (tests), the drawing has it under General.

## The test check, after the merge of b214540e
- The lines above are in the tests now. Of one that was deleted only its id and the moment stay (`dbfail.Left`).
- Red, and the build's: `TestNobodyIsToldOfAPaymentWhileItIsDeleted/by_a_list_from_before`. A night that read
  Stripe's list before the deletion ended the subscription looks at it when all is gone, and tells of a payment
  for nobody. Ask Stripe for the one subscription before it is noted, in `EndForNobody`.
- Red, and the build's: `TestANoteOfMoneyStaysUntilItIsSettled`. A note that is settled after the organization is
  gone keeps its id for good. It goes as it is settled, or with the next `RoundDone`.

## After the test author (c16b019a)
- `EndForNobody` asks Stripe for the one subscription again before it notes anything.
- `RoundDone` takes the settled notes of organizations that were deleted.
- Found in the merge: `lookAtCustomers` took a note for nobody for a second subscription of organization "".
  It could send the wrong email, or pay back by itself. It skips them now (`nobody_test.go`).
- Not covered by a test: on a service without Stripe, the night finishes a deletion that was cut off.

## Joined with feature/phase-3 (T20, T28, T30)

- Merge ba63c08c. The join: the only owner gets "Delete the organization" on the account question; the question of the organization is the part `question` with `Over`, over the Data tab; with the script its button waits for the name (`form[data-typed]`).
- Open, all in test files: `ofNobody` (internal/service/deleting_test.go) lacks the columns of T20, T21 and T29; `notThere` (removing_test.go) lacks `OnlyOwnerOf`; e2e/support/service-pages.ts lacks the two T29 routes and the `unseen` words of accounts.spec.ts lack 27 sentences.

## The mend after the strict review (phase-3/T29-build)

- Findings 1 to 9 and 11 are built; 10 needed none for the wait itself (the write limit ends a reader who stands still), and each deletion now goes by itself, so that a slow one holds up no other (internal/hosted/removing_held_test.go).
- Without Stripe: one whose subscription has ended, or that never had one, is gone at once; one that was cancelled and is not over waits for Stripe; one that pays is refused with a sentence.
- A second press is told "is deleted" only where it is the question form's own (hidden field `from`) and by somebody who was an owner; kept in memory for 5 minutes (pressed.go).
- `.btn-block` wraps a long name. The done page is the one page that needed it.
- After the whole runs: the copy of the service leaves out what its own main database no longer has (`leaveOutGone`); deletions start with `Work.Go`.
- Red, and only a test can mend it: `TestNothingOpensTheDataFileBesideSQLite` needs `"internal/orgs/cut.go removeCut": "the note of a restore, which is no database"` (own_file_test.go); `TestTwoOwnersDeleteTheirAccountsAtOnce` races with itself (hosted_deleting_test.go:303-305); `e2e/support/read.ts:87` takes a tall primary button for a sheet; the list of every-service-page.spec.ts lacks the three sentences said without Stripe.

## The last join (phase-3/T29-join: feature/phase-3 with T21, T22, T23)

- Subscriptions of nobody, one way: `second_subscriptions` without `since`, with `owed`; `deleted_organizations`; an owner's deletion is noted and whoever runs the service is told once (`EndForNobody`), and one that goes on for an organization nobody deleted is only told of.
- A plan that is over since 00:00 of the 1st (`pay.Standing.Over`): the question no longer says that a paid month goes with it. The deletion itself did not refuse it before either (`GoesOn` is false with an end).
- `org.delete.paid` can be drawn in the browser now: a hosted service with the Stripe stand-in (e2e/support/stripe.ts), a plan bought as pay.spec.ts does, then `/admin/organization/delete`; its button "Open payment" leads to `/admin/plan`. Test author's to add; then it leaves the unreached list of every-service-page.spec.ts.

## The payment page that is open (after the trial at Stripe's test account)

- `endAtStripe` closes it first (`closePage`, with `endPage` of the presses, now of `Background`), in the organization's paying turn, so that a press at the page ends before. A page that is gone or ran out is done with; where Stripe is away the deletion stays and is tried again.
- What was paid on it before is found among the customer's subscriptions: money for nobody, ended and told once. Nothing is paid back by itself (the lead's decision).
- Without Stripe a page that can still be paid is waited for. How long one can, where no answer said: Stripe's longest page (24 h, `longestPage` in internal/stripepay) and the hour for which a press is led to it.
