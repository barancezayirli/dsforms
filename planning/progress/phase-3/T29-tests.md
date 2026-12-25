# T29 · tests stage

The commit with `Tests: T29`. Red: `tdd.sh red -- go test -run '^Name$' <package>`, one at a time (a stub ends the whole run). Gone over against a rough build that makes them green, and wrong ones of it.

| Item | Tests |
|---|---|
| R21, AC37, E18: the files, whoever is in it, leftovers beside it | `internal/orgs/removing_test.go` |
| R21, AC36, AC37, ORG-R6, ORG-AC35: who may, the name, what is paid, no row left in any table, nobody finds it from the first step on | `internal/service/removing_test.go`, three rows in `failing_test.go` |
| AC37, AC32, E18, E19, E23, E24: the order, a stop at each step, Stripe away, what is at work in it, a payment for nobody | `internal/hosted/removing_test.go` |
| AC36, AC37, D13, AC5, AC42: the card, the question, the paid page, the end, every address, visitors, two presses, a fault at each query, a backup meanwhile, an install | `hosted_removing_test.go` |
| AC36: an owner alone | rows in `roles_routes_test.go`, `internal/roles/roles_test.go` |
| `org.delete` in a browser, with and without a script, every width and look | `e2e/organization-delete.spec.ts` |

Green from the start, and it stays so: `TestAnInstallDeletesNoOrganization`. Red until the merge with T30: `TestTheOnlyOwnerIsLedToDeletingIt`.

A table that is added later is asked for by itself: `inEveryTable` fails until it is filled for both organizations, and `TestFromTheFirstStepOnNobodyFindsIt` until each method that reads is in one of its lists.

## For the builder

- Stubs: `orgs.Remove`; `service.DeleteOrganization`, `BeingDeleted`, `OrganizationGone`; `hosted.Background.Delete`. `roles.DeleteOrganization` is nobody's until the build gives it to owners.
- Addresses: `GET` and `POST /admin/organization/delete`, one field `name`; the end is `GET /organization/deleted`, for the browser that deleted it alone (as `done` and `after` do it for a password). The card's button is a link, which works without a script. The server never sends "Delete everything" disabled: a script does that.
- The front door leads a second press on, as for leaving. One that passed the door a moment before finds no organization inside: that is led on too, and is no trouble.
- Order: nobody finds it, the subscription, the files, the last row. The other way round, a stop in between has the owner of the service told of a payment for nobody.
- `internal/orgs` may import few packages (`layout_test.go`), so the leftovers of a restore are found by their name there.
- A new template needs its rows in `visit_test.go`, `visitor_pages_test.go` and `internal/handler/templates_test.go`. The states go on `e2e/support/service-pages.ts`, with that of a paid plan (which needs the plans of T21 there), and `org.delete` then leaves `notHere`.

## My choices

- The name: the same letters; blanks at the ends and how many stand between two words don't matter.
- Refused in this order: not an owner, something paid that goes on, another name. An extra alone, a late payment and a smaller plan that follows are paid too. Cancelled for the end of the month is enough.
- Stripe is asked first whether it is cancelled; where it doesn't answer, what is kept here counts.
- The question counts held messages and those that wait. A line with nothing in it is left out, and for one person alone that of the members. It says that a copy stays in our own backups until those are too old.
- The end leads to the organization used last, or "Go on" to naming one, which can be a free one at once. It stays after a reload.
- A payment for an organization that isn't there is ended, and the owner of the service is told once, by Stripe's id; the service pays nothing back by itself. Of what an owner deleted here they are not told.
- What Stripe tells later may name its id, until news are forgotten after a month.
- A file that can't be deleted: nobody finds the organization, and the next night deletes it.
- The other members get no email. They find it gone.

## For the merge with T30

- The page for an only owner gets the link "Delete the organization" to the question of that organization, one for each where there are several.
- "delete the organization" leaves `saysNone` in `TestTheOnlyOwnerIsToldWhatToDoFirst`.
- `TestTheOnlyOwnerIsLedToDeletingIt` is green then: delete it, come back, delete the account.
- `internal/dbfail/holding.go` and its test are the same files on both branches.
- New columns that name a person go into the two lists of `internal/service/deleting_test.go`.

## After the join (phase-3/T29-join)

- The payment page that is open while an organization is deleted: `internal/hosted/removing_checkout_test.go`. It is closed at Stripe before the last row goes. What was paid on it from the first step until then goes the way of `EndForNobody`: it is ended, whoever runs the service is told once, by its id at Stripe, and nothing is paid back by itself. A payment is tried before and after each question that the deletion asks of Stripe. A page that Stripe never answered for is closed too.
- What a night ends for a deleted organization is told once for each: `TestTheNextNightMakesGoodWhatOneCouldNotAsk` holds it to that, also with a question refused.
- `TestKilledAtEachStepOfADeletionThatFindsAPayment` failed now and then: it counted steps between the email and its note, and the night's steps for the other organization come between them. It now asks what the killed program left (`toldAfterAKill`): a second email is right only where the first had gone out and its note was still open. With a mail server that takes 20 ms, each second email was of that kind.
- `org.delete.paid` and the question after a cancelled plan are states of `e2e/support/service-pages.ts`.
- A press on "Go on to payment" that got past the front door before the deletion: `TestNoPageIsOpenedOnceTheDeletionHasBegun`. Its form comes late, so it gets the turn while the page is being closed or after it, for the same choice and for another one. No page is open then, and the press is answered 404, as any later one is.
- What Stripe refuses for good: `TestARefusalForGoodHoldsNoDeletion` (a customer or a price that never was, a customer that was deleted) and `TestARefusalHoldsADeletionOnlyWhileAPageCanBePaid` (403 for every question about a page: the organization stays until the page has run out, and no longer). The made-up Stripe refuses the list of pages and a new page alike, for a customer that never was and for one that was deleted, as the real one was seen to.
