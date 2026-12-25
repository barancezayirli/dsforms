# T29, the build: delete an organization

## Built
- `orgs.Remove`: nobody gets in, who is in it ends first, its database files go.
- `service`: `organizations.leaving_at`; the first step deletes all that leads to it in the same write.
- `hosted`: `Delete`, finished behind, at every start and night; `EndForNobody` (design E23).
- Pages: a card on the tab Data, the question (plain, the box is the screen-builder's), `/organization/deleted`
  (the page of `done`/`after`). `organization.html` and `account_state.html`: no new template.

## For the merge of T21 (needed, nothing fails to compile without it)
1. `Settle` and `KeepCustomer` refuse an organization with `leaving_at` set. `Standing` must go on answering for
   one: `BeingDeleted` reads the customer and the subscription from it.
2. The look calls `b.EndForNobody(ctx, subscription)` for a subscription whose organization is not there.
3. `pay.ASubscriptionForNobody` is a new `About`, kept as news that nobody looked at yet: no new table.

## Red until T21 is in
Everything that deletes asks `Standing`: the deletion tests of `internal/service/removing_test.go`,
`internal/hosted/removing_test.go` and `hosted_removing_test.go`, and what walks every address with an owner.
They were run in a throwaway copy with a small stand-in for `Settle`, `Standing`, `KeepCustomer`, `Look` and the
news: all of T29's passed there, but `TestTheOnlyOwnerIsLedToDeletingIt` (T30).
`e2e/organization-delete.spec.ts` was not run.

## Choices
- A name in the question, the end page and the refusal is not wrapped in isolation marks: the tests read plain.
- The card is on the tab Data (tests), the drawing has it under General.
- A subscription that Stripe no longer has at all would be tried every night, with a line each time.

## One line a test wants (not changed)
`hosted_apart_trouble_test.go`, in `TestOneNoticesNothingOfTheTroubleOfAnother`: beside
`strings.HasPrefix(path, "/admin/members/invite")` add `|| strings.HasSuffix(path, "/send-link")`.
The test takes a part of the `POST` routes by their place in the sorted list. The two new routes move the
places, so `send-link` is now walked where it was not. The fixture has no mail server, the send fails, and the
page says so from memory, which putting the databases back does not undo. It passes with the line.
