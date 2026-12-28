# Payments: technical design

Status: Approved (owner, 2026-12-24)
Phase: 3 · Boards: `design/batch-8/`; `design/batch-2/` (`plan.choose.unfit`, `plan.choose.done`, `plan.billing.free`, `.none`, `.cancelled`, `plan.failed.notice`, `.fixed`, `org.export`, `org.delete`, `account.delete`, `email.account` failed and export). Where the two differ, batch 8 counts · Research: Stripe's documentation, read 2026-12-24 (links in §6) · Code map: auditor at dc03b9ad, 2026-12-24
Every choice below is the lead's proposal (default) unless marked with the owner's date.

## 1. What changes, in one paragraph

Stripe holds what is sold and what is paid; Formward holds a copy of both in the main database and works from the copy alone. A customer's limits are therefore read exactly as today, and a day without Stripe stops nothing but paying. The copy is made by one way in only: *look at Stripe and write down how it stands*. News from Stripe, coming back from the payment page and a round each night all do no more than ask for that look. So news that comes twice, late or never does no harm. Beside it, sending email becomes a number that is counted, and an organization can be packed into one file, or removed.

## 2. Data model

All in the main database, owned by `internal/service`. An organization's own database and an install's stay as they are.

| Table | Holds |
|---|---|
| `plans` (more columns) | `emails` (a number, in the place of the two switches for emails), price, currency, tax included or not, Stripe's ids of the product and the price, the place in the list, still sold or not |
| `extras` | the same for an extra, with what it adds: forms, users, messages, emails |
| `subscriptions` | one for an organization: Stripe's ids of customer and subscription, how it stands, the plan that is paid and the one from the next month on, paid until when, ends then or not, failed since when, the brand and last four digits of the card, when it was last looked at |
| `subscription_extras` | organization, extra, until when if it was stopped |
| `checkouts` | the one open way to the payment page of an organization: its id, by whom, for what, since when |
| `stripe_news` | the id and kind of each news, what it is about, when it came, looked at or not; kept 30 days |
| `emails_used` | organization, month, how many |
| `payment_emails` | which owner was told of which failed payment, as `limit_emails` does it: once, with its claim and its tries |
| `exports` | organization, who asked, when, being made, ready or failed, the file, until when |
| `organizations.leaving_at` | set when it is being deleted: nobody finds it from then on |

`organizations_one_moved`, the rule that one person has one organization on the first plan, no longer stands in the way of falling back there; making or choosing a second one stays refused.
The service has not been released, so plans made by hand on a copy of phase 2 get `emails` from their two switches: on becomes 1,000, off becomes 0.
`backup create` takes all of them along except `checkouts` and `stripe_news`. After a restore every subscription is looked at.

**Files:** `exports/<id>.zip` beside `orgs/`. In no backup.

**In Stripe:** a product with the metadata `formward=plan` or `formward=extra`, one active monthly price, and its settings: `forms`, `users`, `submissions`, `held_days`, `agents`, `emails`; its price says that tax is included; for a plan also `first=yes` on exactly one, which costs 0; `place` for the order. An extra has only what it adds.

## 3. Modules

| Package | What it adds or changes |
|---|---|
| `internal/plan` | `Plan.Emails` for `Notices` and `WaitlistMail`; `Extra`; `Effective(plan, extras, exception, now)`. An exception still wins over both |
| `internal/pay` (new leaf) | pure, no database and no network: `ReadCatalogue([]Product) (Catalogue, []Mistake)`; `Stands(Subscription, now) Standing`: which plan and extras count, until when, what comes next, in grace or not; `Money.String` |
| `internal/stripepay` (new) | the only package that knows Stripe: `Client` for the calls below and `News(body, signature)`. Its official Go library, imported nowhere else (decision record 0007) |
| `internal/stripepay/stripetest` (new, tests only) | a Stripe that runs in a test: made from what the real one answered in T18, with a clock that can be moved, failing cards, and news that can be sent twice, late or never |
| `internal/service` | the tables above; `Settle(organization, Standing)` writes how it stands in one step |
| `internal/hosted` | declares `Till`, the interface `stripepay.Client` fills; the pages of choosing, extras, invoices and failed payments; `Look(ctx, organization)`, the one way in; the address for news |
| `internal/takeout` (new) | makes the file of an organization from its database and the main one |
| `internal/orgs` | `Remove(id)`: closes one organization for good, waits for who is in it, and deletes its files |
| `internal/roles` | `ChangePlan`, there already, for everything about paying; `TakeAll`, `DeleteOrganization`: owners only |
| `internal/cli` | `plan set` and `org plan` are refused once Stripe is set up; `plan check` reads Stripe and says what is wrong; an agreement with one customer is called `org exception` (was `org extra`, which now would mean two things) |
| `internal/config` | `STRIPE_KEY` and `STRIPE_WEBHOOK_SECRET`: both or none; in no log, not even when one is wrong |

`Till`: `Catalogue`, `Customer`, `Checkout`, `EndCheckout`, `Subscription`, `Subscriptions` (Stripe's own list, for the night and after a restore), `Preview`, `Change`, `ChangeLater`, `KeepAsIs`, `CancelAtEnd`, `EndNow`, `PayAgain`, `CardPage`, `Invoices`, `PayBack`. What was paid back or is disputed is part of what `Subscription` answers.

**Addresses:** `/o/{org}/admin/plan/…` for the pages, owners only; `POST /stripe/news` outside of any organization, read whole up to 1 MB, refused without Stripe's signature; it is not there when Stripe is not set up.

**Rules of `AGENTS.md` that change (decision record 0007):** the sixth direct library, `github.com/stripe/stripe-go`, in `internal/stripepay` alone; the new packages and what they import. The program grows by about 2.5 MB (measured).

## 4. Behaviour at the edges

| | Case | What happens |
|---|---|---|
| E1 | News comes twice, late, or in the wrong order | its id is noted, 200 is answered, and the organization is looked at. What the news says is never written down, only what Stripe says when asked |
| E2 | News never comes | coming back from the payment page looks by itself, every few seconds for a minute; the nightly round looks at every subscription |
| E3 | News that can't be worked on now | it stays noted as not looked at and is taken up every 45 seconds with what else is due. Stripe is asked only for a reason, never on the clock but at night: it allows about 500 reads for each payment. A 5xx is answered only when it could not even be noted |
| E4 | Two things ask for a look at one organization at once | one after another; the second one sees what the first wrote |
| E5 | Two clicks, tabs or owners on "Go on to payment" | the same open payment page. Every request that makes or changes something carries a key of its own, so a second try can't do it twice. Stripe keeps a key and its answer, an error too, for a day: after an error what stands there is read first, and a new key is made only for what is missing |
| E6 | Paid on a payment page although a subscription is there already | can't be opened; should it happen all the same, the better one stands (paid and going on, then paid and ending, then late; of two alike the one that began earlier), the other is ended and paid back, and the service's owner is told |
| E7 | Stripe is slow or away | 10 seconds, then `plan.pay.closed`. Pages that only show use the copy; the list of invoices says that it can't be shown now |
| E8 | A bigger plan or an extra whose payment is refused | nothing begins and nothing is owed; the page says that the bank said no, and offers another card |
| E9 | A smaller plan, a stopped extra, a cancelled plan | noted at Stripe for the end of the month; the copy names it as what comes next. "Keep" takes it back |
| E10 | More forms or people come between choosing a smaller plan and its first day | it begins all the same; what is there stays and works, nothing new can be made (ORG-E10) |
| E11 | A monthly payment fails | grace begins at that moment, 14 days. Stripe's own next tries are switched off on that invoice as soon as we look; on day 7 we have it tried again, once. At the end the subscription is ended at Stripe, its open invoice is closed (Stripe leaves it open by itself), and the organization is on the first plan. "Fix payment" leads to the card page first and then has the payment tried again: a card used on the page of one invoice alone would not pay the next month |
| E12 | A plan is changed in Stripe | its limits hold at once for all who have it. A new price holds for new customers; who pays already keeps the old one until they change, as Stripe does it |
| E13 | A mistake in Stripe's settings | the whole new list is left aside and the last right one stays; one email to `CONTACT_EMAIL` for each new mistake; `plan check` shows it at once |
| E14 | An organization has an exception | each number it names holds in the place of what the plan and the extras give together, as today |
| E15 | The number of emails is used | a notice is left out for good; a sending to a waitlist waits where it is; a confirmation of a sign-up is left out. Counted before sending, given back when it surely was not sent |
| E16 | The number of emails can't be read or written | the email is owed and tried again, as with the plan today |
| E17 | An owner leaves or is removed while they pay | the organization goes on paying with their card; the other owners see which one and can change it |
| E18 | An organization is deleted | first nobody finds it, then its subscription is ended at Stripe, then its database is closed and deleted, then what the main database has of it. Whatever step it stops at, the night goes on from there. Stripe keeps its invoices, as the law asks |
| E19 | A visitor sends to a form at that moment | thanked only if the message was kept before; else the page of a form that isn't there |
| E20 | An export while messages come in | what was there when it began. It uses one place behind (ORG-E12), one export of an organization at a time and two of the service; too little room on the disk makes it fail before it starts |
| E21 | The key is for Stripe's test mode and the news is not, or the other way round | refused, and said in the log |
| E22 | A month turns before Stripe has charged for it, or while Stripe is away | what was paid goes on, with the new month's counts, until a look says otherwise. A smaller plan or an end that was noted before begins at 00:00 UTC by the copy alone |
| E23 | Genuine news about something that isn't ours, or about an organization that is gone | 200, and nothing changes; a subscription that is still there for an organization that is gone is ended |
| E24 | Stripe has a subscription of ours that the copy doesn't know (a restore, a stop right after paying) | the night also goes through Stripe's own list and looks at each organization it names |
| E25 | A subscription was changed, ended or deleted at Stripe, by us or by the customer with Link | the next look writes down what Stripe says; one that is gone is the first plan, and nothing is deleted |
| E26 | A payment page was opened before the 1st and is still open after it | it can't be paid any more; the owner chooses again and sees the new sum. Stripe itself would let it be paid, so we have it end at 10:00 UTC on the 1st; a page is open for 30 minutes at least, so one opened in the last half hour can still be paid a little later, for the whole new month |
| E27 | The days left cost less than the smallest sum Stripe takes | the plan begins at once, and Stripe adds the sum to the payment on the 1st (tried, T18). Where the limit is depends on the bank account behind Stripe, so for a sum near it the page says: today, or with the payment on the 1st |
| E28 | Only the payment for a change in the middle of the month was paid back in full | the organization is back on what it had paid before that change |
| E29 | An owner chooses something else while a payment page is open | the open one is ended before a new one opens; if it was paid just then, no new one opens and the organization is looked at |
| E30 | Several things are chosen for the end of the month | the last choice holds, and the page names what else is noted. While a month is unpaid only "Fix payment" and "Cancel" are open. A bigger plan or an extra bought meanwhile comes first, and the note stays at Stripe until it is paid, so a refusal takes nothing away. Then a bigger plan takes the place of the smaller plan or the end that was noted, as its page says; an extra is added to what is noted, and an extra that was to stop still stops. If the program stops in between, the next look does the rest. What was paid last counts |
| E31 | Stripe's settings are taken out while organizations pay | the service doesn't start and says why. A copy to try something on is started from a folder without subscriptions, as the guide says |
| E32 | A payment is disputed | like a failed one, with words of its own. The payment of a month: 14 days, then the first plan. The payment for a change alone (an extra, or a bigger plan within the month): until the 14 days are over all works, then only that change goes, as if the dispute had been lost at that moment (E28), and the plan and extras from before it stay; the notice, the page and the email name what goes and when (owner, 2026-12-27). Both disputed: the rule of the month, by the month's own 14 days (default). A dispute that is decided after that changes nothing by itself: they can add it again |
| E33 | The bank wants the customer to confirm a payment, as many in Europe do | the first payment: Stripe's page asks by itself. A bigger plan or an extra: nothing begins; the owner goes on to Stripe's page of that invoice, and it begins once it is paid there; not confirmed within 23 hours, it is dropped and nothing is owed. A monthly payment: like a failed one, and "Fix payment" leads to that page |
| E34 | A smaller plan is noted and the owner cancels, or the other way round | Stripe allows only one of the two at a time, and replaces one with the other in one step: nothing is taken back before Stripe has taken the new choice. If Stripe refuses it or the program stops, what was noted before still holds |

## 5. Risks

| Risk | How we know | Then |
|---|---|---|
| Stripe as the seller can't do something we count on | T18 tries each call of `Till` in a Stripe test account before any page is built: paying for the days left up to the 1st, changing with a payment, changing later, taking back, paying again, the card page, an invoice's PDF | the fallback is in §6; the owner is told when a page changes |
| Someone gets a plan without paying, or pays without getting it | `stripetest` stops the service between any two steps, and loses, doubles and reorders news at random; afterwards what Stripe has and what the organization has must be the same | the phase does not end |
| A key gets out | no log, page, error, backup or test names it: a test searches all of them for a made-up one | the task is not done |
| Paying breaks what works | phase 1's and 2's tests run unchanged with and without Stripe set up | the task is not done |

## 6. Decisions

| Decision | Choice | Who |
|---|---|---|
| Who takes the payments, who is the seller | Stripe, with Managed Payments (https://docs.stripe.com/payments/managed-payments) | (owner, 2026-12-23 and 2026-12-24) |
| Where plans, prices and limits are set | in Stripe | (owner, 2026-12-24) |
| Email | an extra with a number a month | (owner, 2026-12-24) |
| Stripe's official library or a client of our own | the official one: this is money, and the protocol is not ours | (owner, 2026-12-24) |
| What news is good for | only as a reason to look (https://docs.stripe.com/webhooks: no order, may come twice) | (default) |
| Changing plan and extras | on our pages; Stripe's own page can't change a subscription with several products | (default) |
| The day of payment | the 1st, like the counts; tried with Stripe as the seller, it works. Stripe takes it at 10:00 UTC, because its pages show the customer's own date: at midnight UTC an American would read December 31. The counts turn at midnight UTC all the same (E22) | (default) |
| Changing the card | on Stripe's customer page, opened at the plan, in a setting of its own without "Pause" and "Cancel". Its short card form changes only the customer's card and not the one the plan is paid with, and Stripe refuses that change from our side (tried 2026-12-24) | (default) |
| Trying again after a failed payment | ours: Stripe's next tries are switched off on the open invoice, and the program has it tried once more on day 7 (tried 2026-12-24). A setting in Stripe would be one the program can't check. Stripe's own emails about it are switched off in Stripe; the guide says so | (default) |

## 7. Still open

None.
