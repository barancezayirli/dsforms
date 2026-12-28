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

## The states that phase 3 built

Each looked at with names and emails of 60 letters by `e2e/support/look.ts`: 320, 390, 768, 1280 wide, light and dark at 390 and 1280, axe, keyboard order and focus, 44 px, sideways scroll, cut words; console errors and refused answers were listened for. Pictures of the states of AC6, AC16 and AC26 at 1280, 390 and dark are in the folder above (`AC06*`, `AC16*`, `AC26*`); only 320 and 768 are added here.

| State | How reached (state of `support/service-pages.ts`) | Drawing | What differs | Verdict |
|---|---|---|---|---|
| `org.export.ready` | the data, ready to ask | yes | No tabs of later phases and no "tag", which there are not yet | PASS |
| `org.export.done` | the data, ready | yes | "Prepare a new one" beside "Download" (T28) | PASS |
| `org.export.making` | the data, being made | yes | As ready | PASS |
| `org.export.failed` | the data, failed | yes | As ready | PASS |
| `org.delete.confirm` | delete the organization | yes | Adds "A copy stays in our own backups until they are too old." (D13) | PASS |
| `org.delete.paid` | delete the organization, while a plan is paid | yes | Nothing seen | PASS |
| `org.delete.done` | the organization is deleted | yes | Nothing seen | PASS |
| `account.delete.confirm` | delete your account | yes | Nothing seen | PASS |
| `account.delete.owner` | delete your account, the only owner | yes | A third button, "Delete organization" (AC38) | PASS |
| `plan.pay.waits` | the plan, a payment is being confirmed | yes | The card of the plan has "See plans" and "Payment and invoices"; the drawing has no button there | PASS |
| `plan.usage.admin` | the plan, for an admin where others are on sale | yes | Nothing seen | PASS |
| `plan.choose.done` | the plan, just paid | yes | The heading keeps "… is on the … plan.", "Next payment on" is a line of its own, and "Change plan" stands beside "Payment and invoices" | PASS |
| `plan.choose.three` | the plans | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.pay.nothing` | the plans, left without paying | yes | Nothing seen | PASS |
| `plan.pay.first` | before the payment page | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.pay.closed` | the payment page does not open | yes | Nothing seen | PASS |
| `plan.pay.change` | a bigger plan | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.pay.down` | a smaller plan | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.choose.unfit` | a smaller plan that does not fit yet | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.billing.free` | payment and invoices, never paid | yes | Nothing seen | PASS |
| `plan.billing.extra` | payment and invoices, with an extra | yes | "To pay with another card, choose it there for the plan and save." is not drawn | PASS |
| `plan.billing.cancelled` | payment and invoices, cancelled | yes | The Payment card has "Receipts to", the button and that sentence too; the drawing has card and next payment alone. At 390 "Keep the plan" goes under the words | PASS |
| `plan.failed.notice` | forms, with a payment that failed | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.failed.pay` | a payment to be put right | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.extra.off` | the plan, with an extra on sale | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.failed.fixed` | payment and invoices, once it is put right | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.extra.add` | an extra, for whoever pays | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.extra.on` | the plan, with an extra | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.extra.added` | the plan, with an extra just added | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.extra.stop` | the plan, whether an extra is to stop | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.extra.over` | the plan, with every email of the month used | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `plan.extra.ending` | the plan, with an extra that ends | yes | Looked at in AC6/AC16/AC26, not compared again | PASS |
| `form.notify.extra` | form settings, without email where it is sold | yes | The box says "New messages still arrive in the inbox." before the drawn sentence; the form is the whole real one | PASS |
| `plan.billing.none` | can not be: the first payment has an invoice (PAY-D16) | yes | | NOT REACHED |

## Emails nobody drew (600 wide)

What the Go tests of `internal/hosted` sent, rendered by `letter.Render`, caught by a copy of `letters.go` laid over the build; four that no test sends were written by the program's own functions. Ids of Stripe are replaced by "(id)". Names are those of the tests. No email about a lost dispute was found.

| Picture | Subject | Verdict |
|---|---|---|
| `email-runner-a-change-could-not-be-made.webp` | A change could not be made | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-a-change-was-noted-a-month-late.webp` | A change was noted a month late | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-a-newer-plan-was-not-given-back.webp` | A newer plan was not given back | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-a-payment-for-nobody.webp` | A payment for nobody | PASS |
| `email-runner-a-plan-was-not-kept-in-time.webp` | A plan was not kept in time | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-a-second-subscription-was-ended.webp` | A second subscription was ended | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-a-subscription-for-nothing-that-is-sold-here.webp` | A subscription for nothing that is sold here | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-a-subscription-that-names-no-organization.webp` | A subscription that names no organization | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-a-subscription-that-was-left-at-stripe.webp` | A subscription that was left at Stripe | PASS |
| `email-runner-a-subscription-was-given-to-another-organization.webp` | A subscription was given to another organization | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-an-extra-was-not-kept-in-time.webp` | An extra was not kept in time | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-lines-wait-for-the-next-invoice.webp` | Lines wait for the next invoice | FAIL: the line that leads in to the list ("The organization: …") stands under the list. Also says "charges -19.01 USD" |
| `email-runner-something-is-to-be-done-by-hand-at-stripe.webp` | Something is to be done by hand at Stripe | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-something-to-mend-in-stripe.webp` | Something to mend in Stripe | PASS |
| `email-runner-stripe-doesn-t-sell-a-product.webp` | Stripe doesn't sell a product | PASS |
| `email-runner-stripe-s-list-couldn-t-be-read-for-a-week.webp` | Stripe's list couldn't be read for a week | PASS |
| `email-runner-stripe-says-that-it-has-no-such-subscription.webp` | Stripe says that it has no such subscription | PASS |
| `email-runner-subscriptions-of-organizations-that-are-not-there.webp` | Subscriptions of organizations that are not there | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-what-was-noted-could-not-be-put-back.webp` | What was noted could not be put back | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-what-was-noted-could-not-be-replaced.webp` | What was noted could not be replaced | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-runner-balance-left.webp` | Something is to be done by hand at Stripe | FAIL: the line that leads in to the list ("The organization: …") stands under the list |
| `email-owner-payment-failed.webp` | Your payment did not go through | PASS |
| `email-owner-payment-disputed.webp` | Your payment is disputed | PASS |
| `email-owner-payment-disputed-change.webp` | Your payment is disputed | PASS |
| `email-owner-confirm-payment.webp` | Confirm your payment | PASS |
| `email-owner-late-month-later.webp` | Your plan changes a month later | PASS |
| `email-owner-late-not-kept.webp` | Your plan could not be kept | PASS |
| `email-owner-late-extra-not-kept.webp` | Email could not be kept | PASS |

Not walked here: JavaScript off and reduced motion (the specs of the flows do the former).
