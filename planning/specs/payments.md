# Payments — Hosted: pay for a plan, add email, take your data with you — Product Spec

**ID:** PAY
**Phase:** 3
**Status:** Approved (owner, 2026-12-24). **Scope:** what the hosted service adds so that an organization can pay for more, see what it paid, and leave with its data. Defines desired behaviour, not implementation.
**Related:** `specs/organizations.md`, `design/batch-2/`, `design/batch-8/`, `designs/phase-3-payments.md`

## 1. Purpose
An organization that needs more than the first plan can only write to us today, and we change it by hand. After this phase its owner chooses a plan, pays, changes it and stops again without us. What the plans hold and cost is set in Stripe, not in Formward. Whoever wants to leave takes everything along and leaves nothing behind.

## 2. Scope
### 2.1 In scope
- F34 paying, F62 extras (email is the first), F35 your data. What F31 and F32 left for this phase: "See plans" at every limit.
### 2.2 Out of scope
- Paying for a year; a trial; coupons; a lifetime plan (F55); a price for each user or each email.
- Deciding on plans and prices: they are made in Stripe and are not in this repository.
- Suspending an organization, the legal pages, the service's own agent tools (phase 6).
- Anything a self-hosted install would see.

## 3. Definitions
- **Plan:** what an organization gets: how many forms, people and submissions a month, how long held messages are kept, whether agents may connect. **First plan:** the one a new organization has, and falls back to.
- **Extra:** something added to any plan for its own monthly price. **Email** is the first: a number of emails a month about new messages and to waitlists.
- **Paid month:** a calendar month in UTC, like the month of the counts.
- **Payment page:** Stripe's page. Stripe is also the seller: it adds and pays the tax, and its brand Link writes the receipts.
- **Grace:** the 14 days after a failed payment in which nothing changes.

## 4. Requirements
**Plans come from Stripe (F31, F34, F62)**
- **R1.** Plans and extras, with their names, limits and prices, are made and changed in Stripe, and hold in Formward without a release. (F31, F34, F62)
- **R2.** A mistake there never takes anything from a customer: what was last right stays in force, and whoever runs the service is told what is wrong. (F31)
- **R3.** A plan or extra that is no longer sold stays with whoever has it, until they change it. (F31, F62)
- **R4.** Without Stripe set up, the hosted service works as before: plans by command, and "Ask us for more". (F31)

**Paying (F34, F62)**
- **R5.** Only an owner pays, changes or cancels. Admins see the plan and what is used. (F30, F34)
- **R6.** A card is typed on the payment page only. Formward never receives its number, and keeps of it the brand and the last four digits, if there are any, and nothing else. (F34)
- **R7.** A plan or an extra begins when Stripe says it is paid, never because someone came back from the payment page; waiting messages then go to the inbox. (F32, F34)
- **R8.** More begins at once, and today only the days left in the month are paid. Less begins when the paid month ends, and can be taken back until then. (F34, F62)
- **R9.** Before any payment or change, a page names what it is, what is paid today and what every month. (F34)
- **R10.** A smaller plan can't be chosen while the organization has more forms or people than it allows; the page says what to do. (F34)
- **R11.** An owner sees the invoices, opens each as a PDF, sees which card is used and when the next payment is, and changes the card. (F34)
- **R12.** A payment that fails changes nothing for 14 days. The owners are told at once and on every page, and it is tried again. After that the organization is on the first plan without extras; nothing is deleted. (F34)
- **R13.** A payment that was paid back in full ends what it paid for. (F34)
- **R14.** Whatever order, number or delay Stripe's news comes in, and wherever the service stops halfway, in the end nobody has paid for what they don't have, or has for long what they don't pay for. Nobody is charged twice for one thing. (F34)
- **R15.** News counts only when it is proven to come from Stripe. (F34)
- **R16.** When Stripe doesn't answer, everything but paying works. (F34)

**Email as an extra (F62)**
- **R17.** An organization sends emails about new messages and to waitlists only with a number of emails a month from its plan or an extra. Each email to one address counts as one; emails about accounts, limits and payments never count. (F13, F62)
- **R18.** When the number is used, these emails stop until the next month or until there is more. Messages arrive as before. The owners are told near the end and at the end. (F32, F62)
- **R19.** Where emails are set up, an organization without them reads that none are sent, and how to add them. (F13, F62)

**Your data (F35)**
- **R20.** An owner gets everything the organization has as one file. (F35)
- **R21.** An owner deletes the organization for good. A running plan has to be cancelled first. (F35)
- **R22.** A person deletes their account, unless they are the only owner of an organization. (F35)

**The service**
- **R23.** At every limit an owner finds "See plans"; everybody else reads who can change the plan. (F32)
- **R24.** A self-hosted install works exactly as before, shows nothing of this and never contacts Stripe. (F34)

## 5. Acceptance criteria
**Plans come from Stripe**
- **AC1.** A plan made in Stripe is on `plan.choose.three` within a minute, with its name, price and limits as given there. (R1)
- **AC2.** A limit changed in Stripe holds for every organization on that plan within a minute. (R1)
- **AC3.** A plan with a missing, unknown or impossible value changes nothing in Formward; the service's owner gets one email that names the plan and the value. (R2)
- **AC4.** An organization on a plan that is no longer sold keeps it, and nobody else can choose it. (R3)
- **AC5.** A hosted service without Stripe set up shows no price, no "See plans" and no payment page, and all of phase 2's tests pass on it. (R4)

**Choosing and paying**
- **AC6.** `plan.choose.three`, `plan.pay.first`, `plan.pay.change`, `plan.pay.down` and `plan.choose.unfit` match the design. (R8, R9, R10)
- **AC7.** An owner goes from the first plan through the payment page to a bigger one; `plan.choose.done` shows it and the waiting messages are in the inbox. (R7)
- **AC8.** Coming back from the payment page before Stripe's word shows `plan.pay.waits`; opening that address by hand gives nothing. (R7)
- **AC9.** Coming back without paying shows `plan.pay.nothing`, and nothing changed. (R7)
- **AC10.** When Stripe doesn't answer, `plan.pay.closed` is shown, nothing is paid, and messages, sign-in and all other pages work. (R16)
- **AC11.** An admin sees `plan.usage.admin`; every payment address answers an admin, a member and somebody of another organization as one that is not there or not theirs, and changes nothing. (R5)
- **AC12.** The number of a card is never in a request to Formward, in a page, in a log or in a database. (R6)
- **AC13.** A bigger plan in the middle of a month charges the days left, and the page before it named the same sum, in the currency of the plan. (R8, R9)
- **AC14.** A smaller plan holds from the first day of the next month and can be taken back before; nothing is charged or paid back for either. (R8)
- **AC15.** Two clicks, two tabs or two owners at the same moment make one subscription and one payment. (R14)

**Extras and email**
- **AC16.** `plan.extra` in all its states matches the design. (R8, R17, R18)
- **AC17.** Email is added to any plan, the first one included, and counts from the moment it is paid. (R7, R17)
- **AC18.** The email after the last of the month is not sent; the message is in the inbox, and chat and webhook notices go out. (R18)
- **AC19.** An email to a waitlist that is longer than what is left stops there, says how many got it, and goes on when there is more, to nobody twice. (R18)
- **AC20.** The owners get one email when four fifths of the emails are used and one when all are; neither counts. (R18)
- **AC21.** `form.notify.extra` and the waitlist's page without email match the design. (R19)
- **AC22.** Emails about accounts, invites, limits and payments go out without the extra, and are never counted. (R17)

**Invoices, cancelling, failing**
- **AC23.** `plan.billing.free`, `plan.billing.extra` and `plan.billing.cancelled` match the design; our address of a PDF leads the organization's owners to it, and nobody else. (R11)
- **AC24.** A new card typed on the payment page is the one shown and charged next. (R6, R11)
- **AC25.** A cancelled plan works until the month ends; then the organization is on the first plan with nothing deleted, and "Keep the plan" before that day undoes it. (R8)
- **AC26.** `plan.failed.notice`, `plan.failed.pay` and `plan.failed.fixed` match the design; the owners get one email for each failed month. (R12)
- **AC27.** On the 14th day without payment the organization is on the first plan without extras, nothing is deleted, and nothing more is charged. (R12)
- **AC28.** A failed payment that works later leaves everything as it was. (R12)
- **AC29.** A month that was paid back in full ends the plan or the extra at once; a part of it paid back changes nothing. (R13)
- **AC30.** News from Stripe that comes twice, late, in the wrong order or not at all ends in the same plan as news that comes once and in order; what never came is found within a day. (R14)
- **AC31.** News without Stripe's proof, with an old proof or from the wrong mode is refused; genuine news about something that isn't ours changes nothing. (R15)
- **AC32.** The service is stopped between any two steps of a payment, and after the next start the organization has what it paid for, once. (R14)

**Your data**
- **AC33.** `org.export` in all its states matches the design; the email about it goes to whoever asked. (R20)
- **AC34.** The file holds every form, message, held message, waitlist, sign-up, rule and member the organization can see, in files a spreadsheet opens; waiting messages are counted in it, not shown. (R20)
- **AC35.** The file is there for 7 days, for owners of that organization only, and is then deleted. (R20)
- **AC36.** `org.delete` in all its states matches the design; it needs the organization's name typed, and no running plan. (R21)
- **AC37.** After deleting, the organization's messages, files, tokens and connected apps are gone from the service, its forms answer as ones that no longer exist, and nothing more is charged. (R21)
- **AC38.** `account.delete` in both states matches the design; it needs the password. (R22)
- **AC39.** After deleting an account it can't sign in, its tokens end, its address gets no more emails from forms, and somebody can sign up with that address again. (R22)

**The service**
- **AC40.** Every limit shows "See plans" to an owner, and to others who can change the plan. (R23)
- **AC41.** `email.account` failed and export match the design in light and in dark, with a plain text. (R12, R20)
- **AC42.** No page, email, tool, setting or guide of a self-hosted install names a price, a plan or Stripe; it makes no request to Stripe; and all tests of phases 1 and 2 pass on it. (R24)

## 6. Decisions
- **D1.** Stripe takes the payments. (owner, 2026-12-23)
- **D2.** Stripe is also the seller and handles the sales tax. (owner, 2026-12-24)
- **D3.** Plans, prices, limits and extras are configured in Stripe. (owner, 2026-12-24)
- **D4.** Email is an extra of its own, for a fixed monthly price with a number of emails, both set in Stripe. (owner, 2026-12-24)
- **D5.** The pages of batch 8. (owner, 2026-12-24)
- **D6.** An extra can be added to the first plan too, without a bigger plan. (default, shown to the owner)
- **D7.** Every payment is for a calendar month, because the counts are; the first one is for the days left. (default)
- **D8.** A month begins again with a full number of emails; what was left is not carried over. (default)
- **D9.** A message that came while the emails were used up is not emailed later; it is in the inbox. An email to a waitlist goes on. (default)
- **D10.** A dispute counts as a failed payment: 14 days, then the first plan. Where only the payment for a change is disputed (an extra, or a bigger plan within the month), only that change goes after the 14 days, and the plan stays; the notice, the page and the email say which. (owner, 2026-12-27) A dispute that is won later brings nothing back by itself, because deciding takes months. (default)
- **D11.** Whoever falls back to the first plan keeps the organization even when they have another one on it. (default)
- **D12.** The payment page and receipts belong to Stripe, so their look and language are Stripe's; Stripe may show and take the sum in the customer's own currency. (default)
- **D13.** A deleted organization stays in the service's own backups until those are too old, and the page says so. (default)
- **D14.** The price decides whether a change is more or less; whether forms and people fit is checked for every change. Cancelling is always possible, and ends the extras too. (default)
- **D15.** Only owners see that a payment failed. (default)
- **D16.** States nobody drew are built from the shared parts and shown to the owner in pictures before they are built: email added on the first plan without a card; the first plan with old invoices; after an account was deleted; the only owner of several organizations; words for a payment without a card. `plan.billing.none` can't happen, since the first payment has an invoice. (default)
- **D17.** Whoever has the biggest plan reads "Ask us for more". (default)
- **D18.** A customer can also cancel or ask for money back at Link, on Stripe's side; it counts as if done here. (default)

## 7. Open questions
None.
