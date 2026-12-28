# Phase 3 · Payments — report

Status: done, 2026-12-28. Written by the lead.

## In short

Somebody who uses the hosted service can choose a plan, pay for it, change it, add emails to it, cancel, and take everything with them or
delete it. Plans, prices, limits and extras are set in Stripe, without a release. Stripe is the seller: it takes the payment, the sales tax
and writes the invoice. A self-hosted install sees nothing of all this and works as before, without a limit.

## 1. Scope

- Range: `600a5935..6efe5d44` on `feature/phase-3`. Plan: `planning/specs/payments.md`, `planning/designs/phase-3-payments.md`,
  `planning/epics/phase-3-payments.md`. What was tried at Stripe: `planning/research/phase-3-stripe.md`.
- 14 tasks, and the rounds of fixes from the phase's end.

| Task | What it brought |
|---|---|
| T18 | Every call to Stripe that is needed, each tried with a test account first |
| T19 | Emails have a number in each plan, and an extra adds to it |
| T20 | Plans and extras are read from Stripe, and checked by `formward plan check` |
| T21 | What is paid is what counts, whatever news from Stripe is lost, late or comes twice |
| T22, T23 | Choosing a plan and paying; the way there from every limit |
| T24 | A bigger plan at once, a smaller one from the 1st |
| T25 | Email as an extra: add it, stop it |
| T26 | Invoices, the card, who gets the receipts, cancelling |
| T27 | A payment that fails, is disputed or paid back |
| T28, T29, T30 | Taking everything along; deleting an organization, and an account |
| T31 | The whole of it, on both kinds of service |

Which criterion each task closed is in the epic, with its tests in `planning/progress/phase-3/`.

## 2. Trace and gaps

`wf trace --phase 3`: every requirement, criterion and task is named, and none is without a test. Three readers went over the whole range: one the
money, one the pages, one what exists twice.

- **What existed twice has one place**, and three files that had grown too long are cut by subject.
- **Kept on purpose:** the sentence over the extras stands in two pages; one more shared part would have cost more than it saves.

## 3. The review

Each task had a strict review, the money several. Every finding was mended, its test first. The ones that mattered most:

- **A refund of a bigger plan in the middle of a month gave the money back almost twice.** The made-up Stripe of the tests gave one line another
  day than the real one does, so every test was green. Found by running the finished program's own client against Stripe's test mode.
  Mended, the made-up Stripe with it.
- **A purchase that reaches Stripe late,** after the owner has already chosen something else, is undone as a whole: the money goes back to the card
  and the later choice stands.
- **A part given back could undo a purchase.** One cent paid back on a bigger plan or an extra, while that purchase was still being finished, could let
  an older choice win: the plan bought would have ended on the 1st. Found when the rules of payment got tests of their own; before, only whole pages asked them.
- **The card that pays was not always the card we named.** Stripe charges the customer's card where a plan has none of its own. The service read only the
  plan's, said "There is no card", and offered no way to pay. It reads both now, and hears of a new card at once.
- An owner could have had their export made, and emailed, without end. There is a limit now.
- One owner's page loads could have used up what Stripe allows the whole service. Each organization has its own bound now.
- "Cancel" did nothing where an end for a later month had been set by hand at Stripe.

## 4. The full gate

GitHub's run of `6efe5d44`: all 66 jobs green. Every Go test with `-race` in 64 parts, the browser tests in Chromium, and the coverage of every package over
its minimum (the rules of payment 100%, the hosted service 93.5%, the part that speaks to Stripe 91.3%). `wf trace` and `wf test-check` are green, and
no key, account id or price is in what was added. Go has an open fault in how it reads small arrays; a search over all 138 packages finds nowhere that it could show.

## 5. By hand

Each of the 42 criteria was done in the running program, with the test account of Stripe where it can show it and with the made-up Stripe and its clock
where weeks have to pass. Records and pictures: `planning/qa/phase-3/`.

- First round: 38 passed. Three failed for how a page looked (AC6, AC16, AC26), and one is GitHub's run (AC42).
- Second: AC26 passed; four small differences from the drawings were mended for AC6 and AC16. AC6 and AC16 passed after that, with the pictures taken anew.
- Screens: 188 pictures of every state, light and dark, wide and narrow: `planning/qa/phase-3/screens/index.md`. Five last words and buttons were mended after them.
- **The finished client at the real Stripe, in test mode,** exact to the cent, the month after included: a bigger plan paid back; an extra paid back; a purchase that
  comes late, cheaper and dearer; an extra that was added by hand; a purchase of which a part is given back; a card that is changed and removed.
- **Not tried:** a restricted key; real money; a real bank's dispute.

## 6. Decisions I made myself

**Paying and changing**
- What was paid last counts. The order of choices is the order in which the owner pressed.
- While it isn't clear whether a purchase went through, the page says "being confirmed" for a minute. Then it says once "That could not be done", and every
  choice is open. If the purchase still arrives later, see section 3.
- While a bigger plan is on its way, only cancelling and the free plan can be chosen.
- While a payment is missing, nothing else can be chosen until it is paid. "Keep my plan" works all the same.
- Choosing a smaller plan drops a bigger one that still waits for the bank.
- An invoice of $0 stays in the owner's list.

**Money that goes back**
- Each month is paid once and at the right price. Whatever was taken beyond that goes back once.
- A dispute won after its 14 days brings nothing back by itself; the owner can choose the plan again.
- Once an organization is deleted, nothing that Stripe still takes afterwards is kept.
- Where Stripe refuses for good what has to be done, the runner gets one email that names each invoice.

**Emails**
- A plan with no emails sends no link to an address outside the organization. One whose emails are used up still sends that link, uncounted.
- An email added on the last day of a month brings the full number for that month.

**Running the service**
- With Stripe set up, `plan set` and `org plan` are refused; exceptions with `org exception` still work.
- An export: five at once, then one every five hours, for each organization and each person.
- Stripe is asked for a reason, never on the clock but at night. What it refuses is asked again at growing gaps.
- Who changes a subscription by hand in Stripe prorates from today, never from the first of the month (`docs/hosted.md`).
- A subscription that nobody here knows is never ended; the runner is told once.

**How I worked**
- The end of the phase took much longer than it should have: rare cases of payments, each mended by itself before I looked for what they shared.
- From now on the finished program itself is tried at the real service before a change to it is merged, and not only the calls it makes.
- From now on (owner, 2026-12-28): a task runs the tests of what it changed, a merge the full suite on GitHub; the findings on a task are fixed in one round.

## 7. Questions for you

Each has my pick, and nothing waits for them.

1. **Pages nobody drew.** Their pictures are `planning/qa/phase-3/screens/undrawn-*.webp`. Is there one you want otherwise? *Pick: as they are.*
2. **"Prepare a new one"** stands beside an export that is ready. *Pick: keep it.*
3. **"Delete organization"** stands on the page that says an owner has to be named first. *Pick: keep it.*
4. **"Add email" or "See plans"** on the page for writing to a waitlist, when a plan has no emails. *Pick: "Add email", it is the shorter way.*
5. **Adding internal/reach and internal/twenty** to the packages whose changes always get a strict review. *Pick: yes.*
6. **A second note to Stripe** about its page for replacing a card. *Pick: send it; the text was shown to you.*

## 8. What only you can do before this works for real

- A live account of Stripe with Managed Payments switched on, its products, prices, limits and extras (`docs/hosted.md`), and the address for its news.
- In Stripe's settings: the name that customers see on the payment page, invoices and bank statements; Stripe's own emails about failed payments switched off.
- With the first real payment: look at which address the receipt goes to.
