# Phase 3 — Payments
Status: Approved (owner, 2026-12-24)
Spec: specs/payments.md · Design: designs/phase-3-payments.md · Handoff: the pictures in design/batch-8 and batch-2
Done when: an owner pays for a bigger plan and for email with a test card, changes and cancels them, a failed payment ends as the page said, an organization is exported and deleted; and a self-hosted install shows none of it.

## Background
Plans exist since phase 2, but only we can change one, by command. Now they come from Stripe, and an owner pays without us. First what Stripe really does, and the counting of emails. Then the copy of what is sold and what is paid, which everything else reads. Then the pages. Beside it, taking the data along and leaving.

No real price or plan number stands here or in a test. Where a case needs one, the test makes one up.

T19, T28 and T30 need nothing of Stripe and can be built before there is a test account.

## Waves
- W1: T18 ∥ T19      (T18 owns internal/stripepay, config, go.mod; T19 internal/plan, service and every way of sending)
- W2: T20 ∥ T28      (T20 owns internal/pay, cli, router.go and the plans in service; T28 internal/takeout and the "Data" tab; each its own tables in the schema)
- W3: T21 ∥ T30      (T21 owns the subscriptions and hosted.go; T30 the account page and access)
- W4: T22 ∥ T29      (T22 owns the plan pages; T29 orgs and the "Data" tab)
- W5: T23 ∥ T24      (T23 owns the limit boxes and mcpserver; T24 the pages of choosing)
- W6: T25 ∥ T26      (T25 owns the plan page and the forms' settings; T26 the page of payment and invoices)
- W7: T27
- W8: T31

### T18 · Stripe: every call we need, tried and recorded
Status: done
Covers: PAY-R15, PAY-R16, PAY-AC10, PAY-AC31
Depends on: none
Touches: internal/stripepay (new), internal/stripepay/stripetest (new), internal/config, go.mod, AGENTS.md §3 and §4
Builder: adapter-builder · strict review

#### Why
Some of what we count on is only described, not shown, for Stripe as the seller. So each call is tried in a Stripe test account first, and what it answered becomes the Stripe our tests run against. Needs a test account of the owner. Design: §3, §5.

#### Rules
- What was tried, and what came back, goes into planning/research/phase-3-stripe.md without any key, account or customer id.
- First of all: does a card that is changed on Stripe's page pay the next month; can the first payment end on the 1st; what is taken when the days left cost less than Stripe's smallest sum; smaller, then cancel, then keep; what a customer can do at Link. Time is moved with Stripe's test clocks. Known already (2026-12-24): the first payment ends on the 1st; a test clock works with Stripe as the seller; the card is changed on Stripe's customer page at the plan, not by its short form (design §6). What can't be done as drawn comes back to the owner before a page is built.
- A test never talks to the real Stripe.

#### Interfaces
Consumes: nothing
Produces: `stripepay.Client` with every call of `Till` (design §3); `News(body []byte, signature string) (News, error)`; `stripetest.New(t)`; `config.Hosted.StripeKey`, `StripeWebhookSecret`

#### Cases
- PAY-AC10: Stripe can't be reached, takes longer than 10 seconds, or answers an error or something unreadable → each call ends by then and says that Stripe is away; none says "paid" or "nothing there" (design E7)
- PAY-AC10: Stripe did what was asked and its answer was lost; the same is asked again → one customer, one subscription, one charge (design E5; shared with T22)
- PAY-AC10: Stripe keeps answering the error of the first try for the same key, or the key is more than a day old → what stands at Stripe is read first, and only what is missing is asked for with a new key (default; shared with T22)
- PAY-AC31: genuine news, also with foreign letters, and with two proofs of which one is ours while the secret is being changed → taken (default)
- PAY-AC31: news with no proof, one byte changed, or the proof of another secret → refused, nothing noted (R15)
- PAY-AC31: genuine news sent again when its proof is just under and just over 5 minutes old → the first is taken, the second refused (default)
- PAY-AC31: news of test mode with a live key, or the other way round → refused, and the log says which is which (design E21)
- PAY-AC31: news of exactly 1 MB, of more, and an empty one → the first is read whole, the others are refused, and no more than 1 MB is ever read (design §3)
- PAY-AC31: genuine news about another product on the same Stripe account, or of a kind we don't know → known as not ours, no error (design E23; shared with T21)
- PAY-R15: only one of the two settings, the two swapped, or one with a blank in it → the service doesn't start and names the setting, never its value; both missing → it starts without payments (design §3)
- PAY-R16: Stripe says how a subscription stands with a word we don't know → an answer of its own that is never read as paid nor as ended (default; shared with T21)
- PAY-R16: more products, prices or invoices than one answer of Stripe holds, and the second answer fails → all of them, or an error; never a short list (default; shared with T20)
- PAY-AC13: a first payment on the 1st, in the middle of February, on the last day, and on a page that stays open over the 1st → the days left are charged and the next payment is the whole sum on the 1st; what Stripe does on the last two is written down (D7, design E26 and E27; shared with T22 and T24)
- PAY-R15: a made-up key and secret, with each of the failures above and with Stripe's own message about a wrong key → neither, nor a part of one, is in a log or an error; a test that would reach the real Stripe fails (design §5)

#### Criteria
- [x] PAY-AC10
- [x] PAY-AC31

### T19 · Email is a number, and an extra adds to a plan
Status: done
Covers: PAY-R17, PAY-R18, PAY-AC17, PAY-AC18, PAY-AC19, PAY-AC20, PAY-AC22
Depends on: none
Touches: internal/plan, internal/service, internal/hosted, internal/broadcaster, internal/handler, internal/cli, e2e/support/hostedfolder, docs/hosted.md
Builder: adapter-builder · strict review

#### Why
Today a plan says yes or no to emails. Sold for a price, they need a number, counted for every way an email about a message or to a waitlist goes out. Until an extra can be paid, only a plan or an exception gives emails. Design: §2, E15, E16.

#### Rules
- One place counts, for all ways of sending. A way added later that doesn't ask it fails a test.
- The word "extra" means only this from now on; the agreement with one customer becomes an exception everywhere.

#### Interfaces
Consumes: nothing
Produces: `plan.Plan.Emails`, `plan.Extra`, `plan.Effective(plan, extras, exception, now)`; `service.TakeEmail`, `GiveEmailBack`, `EmailsUsed`; tables `extras`, `subscription_extras`, `emails_used`

#### Cases
- PAY-AC17: a plan with no emails and an extra of 100; a plan with 50 and the same extra → 100 and 150 a month; messages from before the extra are not emailed afterwards (R17, D9)
- PAY-AC17: an exception names a number of emails → it holds in place of plan and extra through its last day, then their sum again; `org exception` sets it, and `org extra` changes nothing and names the new command (design E14, §3)
- PAY-AC18: one email is left and two messages come one after the other → the first is emailed, the second is in the inbox without one, and its chat and webhook notices go out (AC18)
- PAY-AC18: one email is left and a message, a sign-up and a sending to a waitlist ask at the same moment → one email goes out (default)
- PAY-AC18: the mail server refuses an email; another is handed over and never confirmed → the first counts nothing and can be tried again, the second stays counted (design E15)
- PAY-AC18: the service stops between counting an email and sending it, or an organization is put back from a copy → no email beyond the number is ever sent, and none that went out is given back (default)
- PAY-AC18: the number can't be read or written for a while → the email is owed, and goes out once and counts once when it can (design E16)
- PAY-AC18: a message of the last minute of a month whose email goes out on the 1st → counts in the new month, which begins with the full number and nothing carried over (D8, default)
- PAY-AC19: a sending to 10 people with 4 emails left, stopped and started again in between → 4 get it and the page says 4 of 10; with more emails, or on the 1st, the other 6 get it, nobody twice (AC19)
- PAY-AC19: somebody signs up when the emails are used up → they are on the list, get no confirmation, also not later, and the page after signing up promises none (design E15)
- PAY-AC20: emails reach four fifths, rounded up, and then all → each owner gets one email for each; where one email reaches both, only the second; with no emails at all, none; more emails in the same month → told again only when the new number is near (AC20, as ORG-AC24)
- PAY-AC22: emails are none or used up; sign-up, password, invite, limit, and the question to an address whether it wants a form's emails → all go out, and the count stays (AC22)
- PAY-R17: a way of sending added later that doesn't ask the one place → a test fails and names it (task rule)
- PAY-R17: plans from before with both switches on, only one of them, and none → 1,000, 1,000 and 0 emails; a second start changes nothing (design §2, default for only one)
- PAY-R18: held by the cases of PAY-AC18, PAY-AC19, PAY-AC20

#### Criteria
- [x] PAY-AC17
- [x] PAY-AC18
- [x] PAY-AC19
- [x] PAY-AC20
- [x] PAY-AC22

### T20 · Plans and extras come from Stripe
Status: done
Covers: PAY-R1, PAY-R2, PAY-R3, PAY-R4, PAY-AC1, PAY-AC2, PAY-AC3, PAY-AC4, PAY-AC5
Depends on: T18, T19
Touches: internal/pay (new), internal/service, internal/hosted, internal/cli, hosted.go, router.go, docs/hosted.md
Builder: adapter-builder · strict review

#### Why
The owner of the service sets names, prices and limits in Stripe. Formward takes them over, and never takes over a mistake. Design: §2, E12, E13.

#### Rules
- The guide says, step by step, how a product is set up in Stripe, with made-up numbers.

#### Interfaces
Consumes: `stripepay.Client.Catalogue` (T18); `plan.Extra` (T19)
Produces: `pay.ReadCatalogue`; `service.TakeCatalogue`; `plan check`; `POST /stripe/news` and `service.NoteNews`; the plans on sale in order, for T22

#### Cases
- PAY-AC1: three plans and an extra are made in Stripe → within a minute, without a restart, they are the list on sale, with name, price and limits, ordered by `place`; the same place twice → the cheaper one first (AC1, D3, default for the same place)
- PAY-AC1: the news about a change never comes → the new list holds within a day, and at once after the service starts (default)
- PAY-AC1: names with `<b>`, quotes, signs a terminal obeys, or 60 foreign letters → shown as typed on pages, in emails and by the commands, and none breaks a page (default)
- PAY-AC2: a limit is raised, another is set below what an organization has → waiting messages come in; nothing is deleted there, what is there works and nothing more can be made (AC2, as ORG-E10)
- PAY-AC2: a price is changed → new customers get the new one; who pays keeps the old one, sees it as theirs, and the new limits hold for both (design E12; shared with T24)
- PAY-AC3: a setting that is missing, unknown, "abc", "-1", "1.5", "1,000", "unlimited" or too big; " 5 " → each of the first is a mistake that names plan, setting and value, the last is 5; `plan check` says the same at once and changes nothing (AC3, default)
- PAY-AC3: no first plan, two, or one that costs something; a price that is missing, there twice, by the year, in another currency than the others, or without its tax included → a mistake that names the plan (design §2, E13)
- PAY-AC3: a mistake in one plan while another was changed rightly → neither holds; with the mistake mended both do, without a restart (design E13)
- PAY-AC3: the same mistake is seen a hundred times and after a restart; then a second one; then the first is mended and made again → one email, one more, one more (design E13)
- PAY-AC3: Stripe is away, answers half of the list, or has not one product of ours → the last right list stays whole; the first two send no email, the last one does (default)
- PAY-AC4: a plan is taken off sale while two organizations have it → both keep it with its limits, nobody else can choose it, and one that left can't go back (AC4)
- PAY-AC4: another plan becomes the first one → new organizations get it, those on the old one stay there, and whoever falls back from now on falls to the new one (default)
- PAY-AC5: without Stripe set up → no price, no "See plans", `plan set` works, `POST /stripe/news` isn't there; with it `plan set` is refused and says where plans are changed (AC5, design §3)
- PAY-AC5: Stripe is set up on a service with plans made by command → organizations on them keep them as plans no longer sold, until they change (R3, default)
- PAY-R1: held by the cases of PAY-AC1, PAY-AC2
- PAY-R2: held by the cases of PAY-AC3
- PAY-R3: held by the cases of PAY-AC4
- PAY-R4: held by the cases of PAY-AC5

#### Criteria
- [x] PAY-AC1
- [x] PAY-AC2
- [x] PAY-AC3
- [x] PAY-AC4
- [x] PAY-AC5

### T21 · What is paid is what counts
Status: done
Covers: PAY-R7, PAY-R14, PAY-AC30, PAY-AC32
Depends on: T20
Touches: internal/pay, internal/service, internal/hosted, internal/stripepay, internal/cli, hosted.go
Builder: adapter-builder · strict review

#### Why
News from Stripe can come twice, late, in the wrong order or never. Whatever comes, the organization must end with what it paid for. Design: E1 to E4, E6, E14, E21.

#### Rules
- Only `Look` writes how a subscription stands. A test finds any other way.

#### Interfaces
Consumes: `Till`, `News`, `stripetest` (T18); the catalogue and the address for news (T20)
Produces: `pay.Stands`; `hosted.Look(ctx, organization)`; `service.Settle`; the nightly comparison

#### Cases
- PAY-AC30: the same news twice, a hundred times, and an older one after a newer → each is answered 200, and the plan is the one Stripe names when asked (design E1)
- PAY-AC30: no news comes: with somebody back from the payment page, and with nobody → the plan is there within a minute, and after the next night (design E2)
- PAY-AC30: the news can't be noted; it is noted and Stripe is away → a 5xx so that Stripe sends it again; 200, and it is worked on when Stripe is back (design E3)
- PAY-AC30: two looks at one organization, where the older answer of Stripe arrives last → the newer one stands (design E4)
- PAY-AC30: genuine news about another product, an unknown customer, or an organization that is gone → 200, nothing changes, no second try by Stripe (design E23; shared with T18)
- PAY-AC30: a copy from before a payment is put back → within a day the organization has what it paid for (design E24; shared with T29)
- PAY-AC30: the subscription is changed, cancelled or deleted at Stripe without us → the organization has what Stripe says, on the first plan where nothing is left, with nothing deleted (design E25; shared with T26)
- PAY-AC32: the service is stopped after each step: payment page made, paid, news noted, looked, written, messages let in → after the next start the plan is there, paid once, and each waiting message is in the inbox once (AC32)
- PAY-AC32: a second subscription of one organization, and a stop between ending it and paying it back → the better one stands (paid and going on, then paid and ending, then late; of two alike the earlier), the other is ended and paid back once, and the service's owner is told once (design E6)
- PAY-R7: the payment page was left, has run out, or the bank is still thinking → nothing counts until Stripe says "paid" (R7)
- PAY-R7: a bigger plan is paid while more messages wait than it has room for → the oldest come in up to its number, the rest wait; an email extra that is paid lets a stopped sending go on from that moment (R7, AC17; shared with T24)
- PAY-R14: it is the 1st and Stripe charges an hour later, or is away for three days → plan and extras go on without a gap (design E22; shared with T27)
- PAY-R14: a smaller plan and a cancellation are noted, and Stripe is away over the turn → the old plan holds at 23:59 UTC of the last day, February too, and the new one at 00:00 (design E22; shared with T26)
- PAY-R14: an organization falls back while its owner has another one on the first plan → it falls back all the same, and a third on the first plan is still refused (D11, design §2)

#### Criteria
- [x] PAY-AC30
- [x] PAY-AC32

### T22 · Choose a plan and pay
Status: done
Covers: PAY-R5, PAY-R6, PAY-R9, PAY-AC1, PAY-AC7, PAY-AC8, PAY-AC9, PAY-AC10, PAY-AC11, PAY-AC12, PAY-AC15
Depends on: T21
Touches: internal/hosted, internal/handler, templates, static, e2e
Builder: screen-builder · strict review
Handoff: `plan.choose.three`, `plan.pay.first`, `plan.pay.waits`, `plan.pay.nothing`, `plan.pay.closed`, `plan.choose.done`, `plan.usage.admin`

#### Why
At a limit an owner could only write to us. Now they choose a plan, pay for it, and come back to the messages that waited. Design: E5, E7.

#### Rules
- The extras under the plans can be ticked for the first payment; adding one later is T25.

#### Interfaces
Consumes: `Look`, `Till.Checkout` (T21, T18)
Produces: the pages under `/o/{org}/admin/plan`; the guard of `roles.ChangePlan` on every payment address; the part that shows a price

#### Cases
- PAY-AC1: the plans and extras on sale are three, and one is changed in Stripe → `plan.choose.three` shows them as given there, the change within a minute (plan.choose.three)
- PAY-AC10: Stripe doesn't answer when an owner goes on to payment → `plan.pay.closed`, nothing is paid, and every page that doesn't need Stripe works (design E7)
- PAY-AC7: an owner presses "Upgrade" → a page names the plan, its price every month and what is paid today for the days left; the payment page asks for the same sum, for the next month from the 1st at 10:00 UTC, which reads as the 1st from Honolulu to Auckland, and for the extra only where it was ticked (plan.pay.first, PAY-D7, PAY-R9)
- PAY-AC7: the payment is confirmed while 0, 1 or 42 messages wait → the plan page names the new plan, and the waiting messages only where there were some, in the right number; they are in the inbox, oldest first (plan.choose.done)
- PAY-AC7: the payment page is opened on the last evening of a month and paid after midnight → the new month is paid once and in full, nothing for the old one, and the organization has the plan (default)
- PAY-AC8: an owner is back before Stripe's word, with JavaScript or without → "Your payment is being confirmed", the old limits still hold, and the page changes by itself or at the next look; after a minute without word it still never says that the payment failed (plan.pay.waits, design E2)
- PAY-AC8: the address of coming back is opened by hand, with a made-up payment, with one that is still open, or with one that another organization paid → no plan changes, and nothing is told of the other organization (default)
- PAY-AC9: an owner goes back without paying, and another day comes by an old link to the payment page → "Nothing was paid, and nothing changed"; a payment page that was left can't be paid any more once another choice was made (plan.pay.nothing, design E29)
- PAY-AC15: two clicks, two tabs or two owners press "Go on to payment" for the same choice → one payment page, one subscription, one payment (design E5)
- PAY-AC15: two owners choose different plans at the same moment → only the later payment page can be paid; where the first was paid meanwhile, the second owner is led to the plan page, and no second page opens (design E29)
- PAY-AC15: Stripe answers the request for a payment page late or with an error, and the owner presses "Try again" → `plan.pay.closed`, then one payment page; a kept key never gives the old error for ever, and a price that changed meanwhile gives a page with the new price (plan.pay.closed, design E7)
- PAY-AC11: an admin, a member, somebody of another organization and somebody signed out ask every payment address, by link and by a sent form → the admin sees the plan without a button, nobody else learns that it is there, Stripe is not asked, and nothing changed (plan.usage.admin, PAY-R5)
- PAY-R5: an owner is made an admin while the payment page is open, and pays → the organization gets what was paid; the former owner sees the plan as an admin does (design E17)
- PAY-AC12: a card is typed on the payment page → a search of every request, page, log and database finds of it at most the brand and the last four digits, and no form of ours has a field for a card (PAY-R6, PAY-R6)
- PAY-AC7: there are 1, 2 or 5 plans, one with a long name in another script, one without agents, and the organization has one that is no longer sold → each has its name, price and limits, its own is marked, at 320 pixels nothing is cut off or has to be scrolled sideways, and it works by keyboard (plan.choose.three, PAY-AC4)
- PAY-R6: held by the cases of PAY-AC12
- PAY-R9: held by the cases of PAY-AC6

#### Criteria
- [x] PAY-AC1
- [x] PAY-AC7
- [x] PAY-AC8
- [x] PAY-AC9
- [x] PAY-AC10
- [x] PAY-AC11
- [x] PAY-AC12
- [x] PAY-AC15

### T23 · "See plans" at every limit
Status: done
Covers: PAY-R23, PAY-AC5, PAY-AC40
Depends on: T22
Touches: internal/handler, internal/hosted, internal/mcpserver, templates, e2e
Builder: screen-builder · strict review

#### Why
At a limit an owner could only write to us. Now each limit, its email and the answer of a tool lead to the plans.

#### Rules
- One part says it, everywhere.

#### Interfaces
Consumes: the pages of T22
Produces: nothing

#### Cases
- PAY-AC40: each limit is reached (forms, people, messages that wait, hidden spam, agents, emails), on its page, in its email and in the answer of a tool → an owner finds "See plans", an admin and a member read which owner can change it; where Stripe is not set up "Ask us for more" stays (limit.reached, limit.waiting, PAY-R4, PAY-R23)
- PAY-AC40: the organization has the biggest plan that is sold, or one that is no longer sold and is bigger → "Ask us for more", as without Stripe (default)
- PAY-AC40: a person with one organization on the first plan makes a second one → "See plans" of the one they have, if they still own it; else "Ask us for more" (default)
- PAY-AC5: Stripe is not set up → every one of these places says "Ask us for more" as before, on pages, in emails and to agents (R4)
- PAY-R23: a place that names a limit is added later without asking the one part → a test fails and names it (default)

#### Criteria
- [x] PAY-AC5
- [x] PAY-AC40

### T24 · Change the plan: more now, less later
Status: done
Covers: PAY-R8, PAY-R10, PAY-R5, PAY-AC6, PAY-AC13, PAY-AC14
Depends on: T22
Touches: internal/hosted, internal/handler, templates, e2e
Builder: screen-builder · strict review
Handoff: `plan.pay.change`, `plan.pay.down`, `plan.choose.unfit`

#### Why
A customer grows and shrinks, and always knows before what it costs and when it begins. Design: E8 to E10, E30.

#### Rules
- The price decides whether a change is more or less; whether it fits is checked for every change.
- The first plan's "Go down" checks and keeps the extras; "Cancel" (T26) always works and ends them.
- The moment for which a sum was named, and the sum, stay on the server (or are signed together with the organization, the subscription and the prices). What a form sends of them decides nothing.

#### Interfaces
Consumes: `Till.Preview`, `Change`, `ChangeLater`, `KeepAsIs` (T18); the pages of T22
Produces: the page that names a sum and then takes exactly it, for T25

#### Cases
- PAY-AC13: a bigger plan is chosen in the middle of a month, on the 1st, on the last day, and in February → the page names the sum for the days left, exactly that sum is charged, and the full price from the next 1st (plan.pay.change, PAY-R8)
- PAY-AC13: the page with the sum was opened an hour ago, or before the month or the price changed, and is sent now → either the sum it named is charged, or nothing is, and the page asks again with the new one (default)
- PAY-AC13: the form is sent with another moment, sum, price or subscription than the page was made with: later today, the end of the month, last month, another organization's → nothing is changed or charged by what was sent; the page asks again (default)
- PAY-AC13: the bank refuses the payment for the bigger plan or the extra, or wants the owner to confirm it → the old plan stays, nothing is owed, and the page says that the bank said no and offers another card (design E8)
- PAY-AC13: the button is pressed twice, or Stripe answers the first time too late → one change and one payment; the page never says "nothing was paid" where it was (design E5, E7, PAY-AC16)
- PAY-AC14: a smaller plan is chosen → until the last day at midnight UTC everything as before, from the 1st the smaller one, with no sum on any invoice for the change; "Keep my plan" before that leaves it as if nothing had been chosen, at the old price (plan.pay.down, design E9)
- PAY-AC14: a smaller plan is noted, and then the owner chooses a bigger one, stops email, or cancels the plan → the last choice holds, what still stands beside it is named on the page, and nothing noted earlier comes back on the 1st (design E30)
- PAY-AC6: a smaller plan with fewer forms or people than there are, counting invites that wait and what an exception allows → it can't be chosen by the page or by a sent form, and the page says how many to delete, remove or take back; exactly as many as it allows is enough (plan.choose.unfit, design E14, PAY-R10)
- PAY-AC6: the smaller plan has no agents, fewer emails, fewer days for held messages, or fewer submissions than were used this month → it can be chosen, and the page says what stops (plan.choose.unfit, third line)
- PAY-AC14: more forms or people come between the choice and the 1st → the smaller plan begins all the same, all that is there works, and nothing new can be made (design E10)
- PAY-R5: an admin, a member and another organization's owner send every form for changing, stopping and keeping → as in T22's case, and what is paid stays (PAY-AC11, PAY-R8)
- PAY-R8: held by the cases of PAY-AC6, PAY-AC13, PAY-AC14
- PAY-R10: held by the cases of PAY-AC6

#### Criteria
- [x] PAY-AC6
- [x] PAY-AC13
- [x] PAY-AC14

### T25 · Extras: add email, stop it
Status: done
Covers: PAY-R19, PAY-AC16, PAY-AC17, PAY-AC21
Depends on: T24
Touches: internal/hosted, internal/handler, templates, e2e
Builder: screen-builder · strict review
Handoff: `plan.extra`, `form.notify.extra`

#### Why
Someone who only wants emails pays for emails, on any plan. Design: E8, E9, E15.

#### Rules
- While a cancelled plan runs out, "Keep the plan" comes before adding anything.

#### Interfaces
Consumes: the page of T24; the counting (T19)
Produces: the extras on the plan page

#### Cases
- PAY-AC16: an organization on the first plan, without a card, adds email → it goes through the payment page and comes back as for a plan; email is on, the plan is still the first one, and an unpaid try leaves both as they were (PAY-D6, PAY-AC17)
- PAY-AC16: email is stopped → it works until the month ends, "Keep it" takes that back without a payment, and adding it again in the same month is the same as keeping it; after its last day it is paid anew (plan.extra.stop, plan.extra.ending)
- PAY-AC16: the plan has emails of its own, and there are no extras for sale, two, or one that is no longer sold but still paid → the numbers are added up on one line, the card of extras is left out, or has a line for each; what is no longer sold has "Stop" and no "Add" (plan.extra.on, PAY-AC4)
- PAY-AC21: a form's settings, a waitlist's page and the page to write to it are opened without emails, by an owner, an admin and a member → each says that no email is sent and that messages still arrive; the owner has "Add email", the admin reads which owner can; on an install nothing of it is there (form.notify.extra, PAY-R19)
- PAY-AC17: email is paid on the first plan and on a bigger one → it counts from that moment, with the number set in Stripe (R7)
- PAY-AC16: an admin, a member and another organization's owner send every form of the extras; the owner sends one twice → nothing changes for the first three; one extra and one payment for the owner (PAY-AC11, design E5, PAY-R5)
- PAY-R19: held by the cases of PAY-AC21

#### Criteria
- [x] PAY-AC16
- [x] PAY-AC17
- [x] PAY-AC21

### T26 · Invoices, card, cancel
Status: done
Covers: PAY-R11, PAY-AC23, PAY-AC24, PAY-AC25
Depends on: T22
Touches: internal/hosted, templates, e2e
Builder: screen-builder · strict review
Handoff: `plan.billing.free`, `.none`, `.extra`, `.cancelled`

#### Why
Whoever pays needs the invoices for their books, a way to change the card, and a way out. Design: E7, E9, E17.

#### Rules
- none

#### Interfaces
Consumes: `Till.Invoices`, `CardPage`, `CancelAtEnd` (T18)
Produces: the page of payment and invoices

#### Cases
- PAY-AC23: an organization has paid this month's days, a full month, a month that was paid back, one that failed, and one with a sum of 0 → each invoice stands with its day in UTC, its sum in the currency it was paid in and what became of it, the newest first; drafts are not shown (plan.billing.extra, PAY-R11)
- PAY-AC23: it has more invoices than one answer of Stripe holds → all can be reached (default)
- PAY-AC23: a PDF is opened by an owner, an admin, a member, a former owner and an owner of another organization, by its address → only the owner gets it; the others are answered as for an invoice that never was
- PAY-AC23: Stripe doesn't answer → card, next payment and the way to cancel are shown from what is known, and in place of the list that the invoices can't be shown now, never "No invoices yet" (design E7)
- PAY-AC23: a plan has ended and the organization is on the first one → its old invoices are still there, each with its PDF; one that never paid sees "Nothing to pay" (plan.billing.free, default)
- PAY-AC24: an owner types a new card on Stripe's page and comes back → the page shows the new one, and the next payment, a change and a retry all charge that one, not the one the plan was bought with
- PAY-AC24: they come back without a new card, or the news comes late → the old card stays or the new one appears without a second try, and nothing says "changed" before it is (design E1, E2)
- PAY-AC24: it was paid by something that has no last four digits → the page names the way of paying, with no empty "ending in" (default)
- PAY-AC25: the plan with an extra is cancelled, on any day, also on the last one → it asks first and names the day; plan and extra work until midnight UTC of the last day, then the first plan holds, nothing is deleted and nothing more is charged (plan.billing.cancelled, PAY-R8)
- PAY-AC25: "Keep the plan" is pressed before the day, a minute after it, and twice → before, plan and extras go on as they were and the next payment is named again; after, the page says that the plan has ended and leads to the plans; nothing is paid twice (plan.billing.cancelled, design E9)
- PAY-AC25: the owner cancels at Link, on Stripe's side, for the month's end or at once → our page says the same as if it was cancelled here, with its last day; what was ended at once is on the first plan (design E25)
- PAY-AC25: two owners at the same moment, one cancels and one changes the plan → both pages end by saying the same as Stripe has it, and one subscription is there at most (design E4)
- PAY-AC25: whoever pays has another organization on the first plan already → the cancelled one falls back all the same and both stay; a third one can't be made (PAY-D11)
- PAY-R11: the owner whose card and address are at Stripe leaves the organization or is made an admin → the organization goes on paying; the other owners see which card and where receipts go, and can change both; the former owner can open nothing any more (design E17)

#### Criteria
- [x] PAY-AC23
- [x] PAY-AC24
- [x] PAY-AC25

### T27 · A payment fails, or is paid back
Status: todo
Covers: PAY-R12, PAY-R13, PAY-AC26, PAY-AC27, PAY-AC28, PAY-AC29, PAY-AC41
Depends on: T24, T26
Touches: internal/pay, internal/service, internal/hosted, internal/stripepay, templates, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: `plan.failed.notice`, `plan.failed.pay`, `plan.failed.fixed`, `email.account` failed

#### Why
A card runs out and nobody notices. The customer gets two weeks and clear words, and loses nothing they made. Design: E11, §2 `payment_emails`.

#### Rules
- none

#### Interfaces
Consumes: `Stands`, `Look` (T21); `Till.PayAgain`, `EndNow` (T18)
Produces: nothing

#### Cases
- PAY-AC26: the payment of a month is refused → at once each owner has one email and reads the notice on every page of that organization; admins and members read none; plan, extras and messages go on (AC26, R12, default for admins)
- PAY-AC26: the same failure is told ten times, fails again on day 7, and the service stops while it sends → still one email for each owner; the next month that fails → one more (AC26)
- PAY-AC26: an owner's email can't be sent until the payment is made or the plan has ended → no email that is no longer true goes out (default)
- PAY-AC26: a payment fails on February 1 → page and email name February 8 and February 15, in the same words (`plan.failed.pay`, `email.account` failed)
- PAY-AC26: it was paid with something that has no brand or last four digits → the same sentences without them, and no gap (default; shared with T26)
- PAY-AC28: the try on day 7 works, or an owner pays on day 13 with another card → `plan.failed.fixed`, the notice is gone for every owner, everything is as it was, and the next payment is on the 1st with that card (AC28)
- PAY-AC28: two owners pay at the same moment, or one does while Stripe tries by itself → the month is paid once (R14)
- PAY-AC27: one minute before 14 whole days are over, and at their end → everything works; then the first plan without extras, more forms than it allows stay and work, and nothing is charged on the 1st (AC27)
- PAY-AC27: Stripe is away when the 14 days end → nothing is taken before Stripe has been asked; if it was paid meanwhile the plan stays (design E22)
- PAY-AC27: the payment goes through while the subscription is being ended → the organization has the plan, or the money back; never neither (R14)
- PAY-AC27: the service stops between ending the subscription, closing the invoice and noting the first plan → the next start does what is missing, and nothing is charged (R14)
- PAY-AC29: the running month is paid back in full, at once or in two parts; only a part of it is → the plan ends at once and the 1st charges nothing; nothing changes (AC29, default for two parts)
- PAY-AC29: an earlier month is paid back; only a change in the middle of this month is → nothing changes; the organization has what it paid for before that change (default, design E28)
- PAY-R13: the payment of a month is disputed, and the dispute is won, or lost → as a failed payment until then; as it was; as paid back (D10; PAY-D10)
- PAY-D10: only the payment for an extra or a bigger plan within the month is disputed, and not decided 14 days later → all works until then; then that change alone goes, as if lost at that moment, and what was there before it stays (owner, 2026-12-27; design E28, E32)
- PAY-D10: the same with the 1st in between, with Stripe away on the 14th day, with a stop at any step, with another change after it, with something noted for the 1st → each month costs what they have, the other change stays, and what was noted comes (default; design E30)
- PAY-D10: a month and a change of it are both disputed → by the month's own 14 days, then the first plan (default)
- PAY-D10: it is won, or lost, after the 14 days → nothing changes; the owner can add it again (default; design E32)
- PAY-D10: the notice, the page and the email of a disputed change → they name the extra that stops or the plan that they go back to, with the day, and the first plan only where they do go to it (default; design E32)
- PAY-AC41: the email about a failed payment, in light, in dark and as plain text → as drawn, with the days counted from the real one (`email.account` failed)
- PAY-R12: held by the cases of PAY-AC26, PAY-AC27, PAY-AC28, PAY-AC41

#### Criteria
- [ ] PAY-AC26
- [ ] PAY-AC27
- [ ] PAY-AC28
- [ ] PAY-AC29
- [ ] PAY-AC41

### T28 · Take everything with you
Status: done
Covers: PAY-R20, PAY-AC33, PAY-AC34, PAY-AC35, PAY-AC41
Depends on: none
Touches: internal/takeout (new), internal/service, internal/hosted, internal/handler, internal/roles, hosted.go, templates, e2e, docs/hosted.md
Builder: adapter-builder, screen-builder · strict review
Handoff: `org.export`, `email.account` export

#### Why
Someone who can take their data along can trust us with it. Design: §2 `exports`, E20.

#### Rules
- Every cell goes through what already guards a CSV; a new table of an organization that is not in the file fails a test.

#### Interfaces
Consumes: nothing
Produces: `takeout.Write`; the "Data" tab of an organization's settings

#### Cases
- PAY-AC33: an owner presses "Prepare the export" → the page says that it is being made and can be left, then shows the file with its size and last day; one email with the same day goes to whoever asked, and to no other owner (org.export.making, org.export.done, email.account export)
- PAY-AC34: an organization has some of everything → the file holds its forms, messages, held ones, waitlists, sign-ups, rules, members and what was sent to waitlists, as many as the pages count, each with the form it belongs to; an empty organization gets the same files with a header alone (PAY-R20, PAY-R20)
- PAY-AC34: messages and sign-ups wait, and held ones came over the allowance for spam → the file says how many, and no word, sender or address of one of them is in it anywhere (ORG-AC19, ORG-AC21)
- PAY-AC34: another organization has the same names, forms and visitors, and one person is in both → nothing of the other one is in the file, nor which other organizations a member is in (ORG-R6)
- PAY-AC34: the file is searched for passwords, tokens, links of invites and what Stripe is asked with → none is in it (default)
- PAY-AC34: two forms have the same name; one is named "../x", one "a/b:c*", one in Arabic, one with 300 letters → the zip opens on Windows, macOS and Linux with one file for each, and none lies outside its folder (default)
- PAY-AC34: a message has a formula, line breaks, a quote, an emoji, "Zażółć" and 300 fields → opened in a spreadsheet each is in its cell as it was typed, nothing is calculated, and the letters are right (the task's rule)
- PAY-AC33: messages arrive, a form is deleted and visitors write while it is made → the file holds what was there when it began, no visitor waits for it, and what is in one of its files agrees with the others (design E20)
- PAY-AC33: two owners ask at the same moment, or one asks while another is being made → one export; a new one when an old file is there → the old one can be downloaded until the new one is ready (design E20, default)
- PAY-AC33: the program is stopped halfway, or the disk is full → after the next start the page never says "Preparing" for ever: it is made anew once or says that it stopped halfway, no part of a file is left, and visitors' messages still get in (org.export.failed, design E20)
- PAY-AC35: the file is asked for on its last day and the day after, also where nobody has removed it yet, and after a restore that did not bring it back → there until the day the page names; then the page offers to prepare one again, never an error (org.export.ready)
- PAY-AC35: the link in the email is opened by the owner signed in, signed out, by an admin, a member, an owner of another organization, and by whoever asked but is no owner any more → the owner gets the file, after signing in where needed; the others are answered as if there was none, and get no email about it either
- PAY-AC33: an admin opens the organization's settings → no "Data" tab, and a line that names which owner can export everything; a member sees neither (org.settings.admin)
- PAY-AC41: the email is read in light, in dark and as plain text, for an organization with a long name in a script from right to left → it names the organization, the size and the last day, and shows no address of the file but the page's (email.account export)
- PAY-R20: held by the cases of PAY-AC33, PAY-AC34, PAY-AC35, PAY-AC41

#### Criteria
- [x] PAY-AC33
- [x] PAY-AC34
- [x] PAY-AC35
- [x] PAY-AC41

### T29 · Delete an organization
Status: done
Covers: PAY-R21, PAY-AC36, PAY-AC37
Depends on: T21, T28
Touches: internal/orgs, internal/service, internal/hosted, internal/takeout, internal/roles, internal/cli, hosted.go, templates, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: `org.delete`

#### Why
Leaving means that nothing stays behind, also when the service stops in the middle of it. Design: E18, E19.

#### Rules
- none

#### Interfaces
Consumes: the "Data" tab (T28); `Till.EndNow` (T18)
Produces: `orgs.Remove(id)`

#### Cases
- PAY-AC36: an owner types the name → nothing is deleted before; it goes with other spaces around it and with the same letters written another way, not with another name or an empty one; one with quotes, or in a script from right to left, can be typed (org.delete.confirm, PAY-R21)
- PAY-AC36: JavaScript is off, or the organization got another name while the page was open → the button can be pressed, and the server refuses what is not the name of now, and shows that one (default)
- PAY-AC36: a plan or an extra alone runs → "Cancel first", in words that fit an extra too; a cancelled one whose last day is still to come → can be deleted now, and the question says that what is left of the month is not paid back (org.delete.paid)
- PAY-AC36: a payment is open after it failed → cancelling comes first; after the deletion that payment is not tried again (PAY-AC37, design E11)
- PAY-AC36: an admin, a member, another organization's owner and an agent send the form with the right name → refused as everywhere, nothing deleted; two owners send it at the same moment → deleted once, and both read that it is
- PAY-AC37: it is deleted → its database with all files beside it, its exports, members, invites, tokens, connected apps, counts and addresses are gone; every table of the main database is searched for its id and its name, and a table that is added later is searched too
- PAY-AC37: another organization shares a member, an owner and a form name with it → everything of the other one is as before, the person's account too (ORG-R6)
- PAY-AC37: a visitor sends to one of its forms or waitlists before, during and after → thanked only where the message was kept before; afterwards the same page as for a form that never was, with no name of the organization (design E19)
- PAY-AC37: somebody reads its inbox, an agent works, an email to a waitlist is being sent, an export is made and a round is under way → each ends within its own time, none brings a file or a row back, and no email about it goes out later (design E18)
- PAY-AC37: the program is stopped after each step, and Stripe is away for a day → from the first step on nobody finds it, each further step is made up for by the next morning, once, and the service starts and is backed up in between (design E18)
- PAY-AC37: news from Stripe about it comes after it is gone, or it was paid at that very moment → taken in without an error and nothing is made; a subscription that Stripe still has is ended there (design E23)
- PAY-AC37: the owner has another organization, or none → led to the other one by its name, or to naming a new one; they can have one on the first plan again (org.delete.done, ORG-AC35)
- PAY-AC37: the service is put back from an older copy → the organization is there again as that copy had it, on the first plan if Stripe has nothing for it any more; one organization alone can't be put back once it was deleted, and the command says so (PAY-D13, default)
- PAY-AC36: a phone at 320 pixels and a name of 100 letters → the whole question, the field and both buttons can be reached (org.delete.confirm, phone)
- PAY-R21: held by the cases of PAY-AC36, PAY-AC37

#### Criteria
- [x] PAY-AC36
- [x] PAY-AC37

### T30 · Delete your account
Status: done
Covers: PAY-R22, PAY-AC38, PAY-AC39
Depends on: none
Touches: internal/service, internal/access, internal/handler, internal/hosted, hosted.go, templates, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: `account.delete`

#### Why
A person can go without asking us. Design: E17.

#### Rules
- Goes through what already happens when somebody leaves an organization, for each of theirs.
- Somebody in no organization finds it on "Name your organization". Its link to delete an organization is tried with T29.

#### Interfaces
Consumes: nothing
Produces: nothing

#### Cases
- PAY-AC38: the right password is typed → the question first names every organization that is left, none, one or many, long names too; then the account is gone, and a page says so on every open tab's next click (account.delete.confirm)
- PAY-AC38: a wrong password, an empty one, and many wrong ones in a row → nothing is deleted, the field says why, and further tries are slowed down together with those of signing in (ORG-AC7)
- PAY-AC38: the person is the only owner of one, or of three organizations → refused before the password is asked for, each is named, with the way to make somebody an owner or to delete it; the same for a form that is sent without the page (account.delete.owner, PAY-R22)
- PAY-AC38: two owners of one organization delete their accounts at the same moment → one is refused, and one owner is left (ORG-R8)
- PAY-AC38: the only owner makes somebody else an owner, or deletes the organization, and comes back → the account can be deleted at once (account.delete.owner)
- PAY-AC38: somebody who is in no organization any more wants to delete their account → they find the way without making a new one (default)
- PAY-AC39: afterwards they sign in, use an open session on another device, a token, a connected app, a link to reset or to confirm that was sent before → all answered as for one that never was
- PAY-AC39: their address was in the settings of forms, the present one and an earlier one → no new message is sent to it from that moment, chat and other addresses still get theirs, and the forms say that no email is set (ORG-D15)
- PAY-AC39: invites they sent wait, and one to them waits in another organization → the ones they sent end; the other one can still be used by whoever signs up with that address (ORG-D15)
- PAY-AC39: somebody signs up with the same address → a new account that has to confirm it, in no organization, with none of the old access, and its earlier forms still send it nothing
- PAY-AC39: the main database is searched for the address after the next night → it is only in what other people wrote themselves, such as an invite to it; not in a session, a link, a count or a note (default)
- PAY-AC39: they asked for an export that is being made, or were to be told of a limit or a failed payment → no email goes to them; the file stays for the other owners (default)
- PAY-AC39: the program is stopped in the middle, or a form's settings can't be written at that moment → the account is whole or gone, never half; where it is gone the address still gets no message (default)
- PAY-AC38: the only account of a hosted service is deleted → it works; on a self-hosted install the last account can't be deleted, as today, and its account page has no such card
- PAY-R22: held by the cases of PAY-AC38, PAY-AC39

#### Criteria
- [x] PAY-AC38
- [x] PAY-AC39

### T31 · The whole of it, on both kinds of service
Status: todo
Covers: PAY-R24, PAY-R5, PAY-R15, PAY-R14, PAY-AC42
Depends on: T23, T25, T27, T29, T30
Touches: tests, e2e, docs
Builder: test-author, then whoever a finding belongs to · strict review

#### Why
Each part is proven by itself. Here a customer signs up, pays, grows, fails to pay, comes back, takes everything along and leaves, while Stripe misbehaves; and an install sees none of it. Design: §5.

#### Rules
- News lost, doubled and reordered at random, the service stopped between any two steps, two organizations at once; at the end Stripe and Formward say the same.

#### Interfaces
Consumes: all of it
Produces: nothing

#### Cases
- PAY-AC42: every page, email, agent tool, command, setting and guide of an install is read → none names a price, a plan or Stripe (AC42)
- PAY-AC42: an install runs over a night and a turn of the month, also with both Stripe settings set → no request to Stripe, and it works as without them (AC42, default for the settings)
- PAY-AC42: an install with data of the last release is upgraded → the same pages and messages, no new table in its data file, and the payment addresses answer as any that doesn't exist (R24, design §2)
- PAY-AC42: all tests of phases 1 and 2 → pass on an install, on the hosted service without Stripe, and with it (AC42, design §5)
- PAY-R14: one customer signs up, pays, adds email, grows, shrinks, takes it back, fails to pay, pays, cancels, exports and deletes → each page is as drawn, and Stripe took exactly the sums the pages had named (Done when)
- PAY-R14: the same with news lost, doubled and reordered by chance and a stop between any two steps → a day later Stripe and Formward say the same and nothing was charged twice; the chance can be repeated from its number (design §5)
- PAY-R14: two organizations of one owner, with the same card, pay, fail and cancel at once → neither ever has what the other paid for, nor sees its invoices (task rule)
- PAY-R14: a year goes by, February and the turn of the year included → twelve payments, each on the 1st in UTC, and each month begins with full counts (D7)
- PAY-R14: the whole service is put back from a copy made before a payment, a cancellation and a deletion → a day later all three are as Stripe has them, and the deleted organization is charged nothing (design §2, design E24)
- PAY-R5: every payment address, for an admin, a member, an owner of another organization, somebody signed out, an agent's token, and a form sent from another site → as one that isn't there or not theirs, nothing changes; an address that is missing in the list fails the test (AC11)
- PAY-R15: a made-up key and secret are looked for in every log, page, email, error, export and copy of the whole journey → in none (design §5)
- PAY-R24: every new page on a phone, in dark, with a long foreign name of the organization and the plan → readable, nothing cut off, every button in reach (default)

#### Criteria
- [ ] PAY-AC42
