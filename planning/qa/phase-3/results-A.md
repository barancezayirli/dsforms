# QA round, phase 3, part A

Commit 0b79d8b0. The built program, hosted, on empty folders, with a Stripe account in test mode (made-up plans), a mail
server that keeps what it gets, and real browsers. News came from Stripe through its `stripe listen` command unless a
line says otherwise. Where a line says "relay", the program was built with only Stripe's address changed, so that a relay
on this computer stood between it and the real Stripe and could cut, hold or stop. Where it says "made-up Stripe", it is
the one of the browser tests, with its clock. The computer was busy, so no time here is a clean measure.

| AC | What was done | What was seen | Verdict |
|---|---|---|---|
| 1 | Made a plan as a product in Stripe | On `plan.choose.three` after 2 s, with its name, price and limits (AC01) | PASS |
| 2 | An organization bought that plan; its forms and submissions were lowered in Stripe | Held after 2 s: the new numbers on the plan page, a second form refused, a fourth message waits (AC02). One organization was on the plan | PASS |
| 3 | In turn: an impossible number beside a good change, a setting taken away, an unknown one, an impossible yes/no | Limits unchanged each time; one email each to the service's owner after about 48 s, naming the plan, the setting and the value (AC03) | PASS |
| 4 | Archived the product of the plan in use | The one on it keeps it; gone from the others' choice; its address leads back to the choice and its form changes nothing (AC04) | PASS |
| 5 | Started without Stripe's settings; signed up, filled to the limits, opened the pages and the payment addresses; ran the specs of phase 2 that use the hosted service | `npx playwright test` of the 12 specs: 256 passed. No price, no "See plans", "Ask us for more"; payment addresses and `/stripe/news` answer 404 (AC05) | PASS |
| 6 | Again at d81408ec: the five pages at 1280 and 390 light and 1280 dark beside their drawings (made-up Stripe) | The bar says "Plan", the tab the page's heading; the rows of does-not-fit have lines and the buttons stand right. Two differences: `AC06-choose.unfit.png` has no third row for what stops (`batch-2/plan.choose.unfit` draws it; the smaller plan here has no agents); `AC06-choose.three.png` says "Added to any plan." where `batch-8/plan.choose.three` goes on "Add or stop one at any time." On purpose: rows for emails and agents on each plan (R17), the button names the day (R8), an "Extras" row before a change (R9), the sentence on the currency (AC13) | FAIL |
| 7 | 70 messages filled the first plan, 2 more waited; bought a bigger plan with a test card | "… is on the … plan now. Your 2 waiting messages are in the inbox."; 72 in the inbox (AC07) | PASS |
| 8 | Relay: paid while every request of the program to Stripe was cut, then opened the relay. Typed the return address by hand before and after | `plan.pay.waits`, then the plan by itself within seconds; by hand nothing is said and nothing changes (AC08) | PASS |
| 9 | Left the payment page by its link back | "Nothing was paid, and nothing changed."; no subscription at Stripe (AC09) | PASS |
| 10 | Relay: every request cut, then never answered; used the rest meanwhile | `plan.pay.closed` (after 11 s where Stripe never answers); 12 pages, sign-in and a posted message work; invoices say they can't be shown now (AC10) | PASS |
| 11 | As an admin, a member and another organization's owner: opened every payment address and sent every form of them | 403 "This page is for owners" or back to Home with "Nothing was changed" for admin and member, 404 for the other; nothing changed here or at Stripe; `plan.usage.admin` as drawn (AC11) | PASS |
| 12 | Searched every recorded request of the browsers, pages, data files, logs and emails for the test cards' numbers | None found; kept are the kind, the brand and the last four digits (AC12) | PASS |
| 13 | A bigger plan with the card that is known | The page named a sum in USD, the invoice has exactly it (AC13) | PASS |
| 14 | A smaller plan, taken back; then (made-up Stripe) chosen again and the month turned | No invoice for either; the old plan until the month turns, the smaller one at 00:05 of the 1st, its first charge at the normal time (AC14, AC14-turn-fake-stripe) | PASS |
| 15 | Two owners in three tabs pressed twice each at once; then both paid on the page at once | One payment page, one subscription, one invoice (AC15) | PASS |
| 16 | Again at d81408ec: off, add, added, on, stop, ending, all used at 1280 and 390 light and 1280 dark beside `batch-8/plan.extra.*` (made-up Stripe) | Add and the question to stop are as drawn. On the plan page (`AC16-extra.off.png` and the others): "Payment and invoices" is bare words on a row of its own, drawn as a button beside "Change plan"; "Counts start again on …" stands under the submissions bar, drawn under "What you use". On purpose: "… is on the … plan." beside the heading (`plan.usage`), rows for emails and agents (R17), the notice has the focus ring after an action | FAIL |
| 30 | With no news: several changes at Stripe by hand, then their events delivered newest first, twice, and the oldest once more. (Made-up Stripe) a subscription ended with no news at all | The plan ends as Stripe has it; the lost end is found by the next night's round (AC30, AC30-night-fake-stripe) | PASS |
| 31 | Sent a real event without proof, with another secret, with an old one, changed, as live mode; then genuine news of a customer that isn't ours | 400 for each of the five, nothing kept; 200 and nothing changed for the last (AC31) | PASS |
| 32 | Relay: the program killed before and after the requests of a first payment, a bigger plan and a smaller plan, and on the way back | After each start: one customer, one subscription, one payment for each thing. Killed before the request for a bigger plan reached Stripe, nothing was taken and the change is not made later (AC32) | PASS |

## Beside the criteria

- Choosing again while a bigger plan waits for the bank (EXTRA-again): choosing it again leads to the same open invoice;
  an extra can't be added meanwhile; choosing a smaller plan voids the invoice without a word of it on the page before.
  Confirmed at the bank, it is paid once.
- An end set by hand at Stripe for a later month (EXTRA-later-end): the pages say nothing of it. "Cancel the plan" moves
  the end to the last day of this month; "Keep the plan" then takes every end away, the one set by hand too.
- A product without a tax code is listed for sale, but its payment page never opens ("does not open right now"), and
  after the product is mended the same choice goes on being refused for a while (EXTRA-no-tax-code). The guide doesn't
  name the tax code, `plan check` says it is right, and no email is sent.
