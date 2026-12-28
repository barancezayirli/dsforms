# Screens at the end of phase 3

Program of 432c5cf6, hosted, on the made-up Stripe and its clock (`e2e/support`), Chromium. Names, plans and prices are made up.

## The states nobody drew (1280 and 390, light)

| State | Picture | How reached | What is seen |
|---|---|---|---|
| 1 | `undrawn-1-disputed-page-*.webp` | the next month paid with a card whose payment is disputed; the page to put it right | PASS |
| 1b | `undrawn-1b-disputed-invoice-line-*.webp` | the same, then payment and invoices | The disputed payment's line says "paid": nothing in the list says it is disputed. Looks odd |
| 2 | `undrawn-2-bank-confirm-*.webp` | a bigger plan with a card the bank asks about; back without confirming | PASS |
| 3 | `undrawn-3-no-card-*.webp` | a bigger plan, the card taken away at Stripe, then the button | Still offers "Upgrade and pay $…" as the main button although there is no card. Looks odd |
| 4 | `undrawn-4-stop-extra-at-once-*.webp` | the 1st at 03:00, the page that asks (no script) | PASS |
| 4b | `undrawn-4b-stop-extra-at-once-box-*.webp` | the same as a box over the page of the plan | PASS |
| 5 | `undrawn-5-plan-has-ended-*.webp` | a failed month, 14 days later "Try this card again" on the page still open | PASS |
| 6 | `undrawn-6-change-again-from-*.webp` | the money of a bigger plan paid back, the former one off sale | Only "Cancel" below the facts, which could read as cancelling the plan. PASS |
| 7 | `undrawn-7-change-disputed-*.webp` | a bigger plan whose payment is disputed | PASS |
| 7b | `undrawn-7b-extra-disputed-*.webp` | an extra whose payment is disputed | PASS |
| 8 | `undrawn-8-email-until-*.webp` | the extra stopped on the page of the plan | PASS |
| 9 | `undrawn-9-being-put-back-*.webp` | as 6, while Stripe does not take the change back | As 6, only "Cancel". PASS |
| 10 | `undrawn-10-bank-said-no-*.webp` | a payment the bank wants confirmed, left, then another card that is refused | PASS |
| 10b | `undrawn-10b-bank-said-no-again-*.webp` | a failed month, "Try this card again" | PASS |
| 12 | `undrawn-12-being-confirmed-*.webp` | paid while the service cannot read Stripe | PASS |
| 12b | `undrawn-12b-confirmed-after-a-minute-*.webp` | the same, the clock 75 s on | PASS |
| 13 | `undrawn-13-too-many-exports-*.webp` | exports asked for until refused | PASS |
| 14 | `undrawn-14-export-ready-new-one-*.webp` | an export prepared | PASS |
| 15 | `undrawn-15-delete-organization-owner-first-*.webp` | the only owner presses "Delete my account" | PASS |
| 16 | `undrawn-16-waitlist-add-email-*.webp` | the page for writing to a waitlist, plan without email, email sold | PASS |
| 11 | none | "That could not be done." was not reached: a Stripe that fails or is busy leaves "being confirmed", a price changed meanwhile is shown anew | NOT REACHED |
