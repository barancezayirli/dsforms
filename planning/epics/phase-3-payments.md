# Phase 3 — Payments
Status: Draft
Spec: specs/payments.md · Design: designs/phase-3-payments.md · Handoff: the pictures in design/batch-8 and batch-2
Done when: an owner pays for a bigger plan and for email with a test card, changes and cancels them, a failed payment ends as the page said, an organization is exported and deleted; and a self-hosted install shows none of it.

## Background
Plans exist since phase 2, but only we can change one, by command. Now they come from Stripe, and an owner pays without us. First what Stripe really does, and the counting of emails. Then the copy of what is sold and what is paid, which everything else reads. Then the pages. Beside it, taking the data along and leaving.

No real price or plan number stands here or in a test. Where a case needs one, the test makes one up.

T19, T26 and T28 need nothing of Stripe and can be built before there is a test account.

## Waves
- W1: T18 ∥ T19      (T18 owns internal/stripepay, config, go.mod; T19 internal/plan, service and every way of sending)
- W2: T20 ∥ T26      (T20 owns internal/pay, cli and the plans in service; T26 internal/takeout and the "Data" tab)
- W3: T21 ∥ T28      (T21 owns hosted.go, router.go and the subscriptions; T28 the account page and access)
- W4: T22 ∥ T27      (T22 owns the plan pages, the limit boxes and roles; T27 orgs and the "Data" tab, and adds its role after T22)
- W5: T23 ∥ T24      (T23 owns the plan page, extras and forms; T24 the page of payment and invoices)
- W6: T25
- W7: T29

### T18 · Stripe: every call we need, tried and recorded
Status: todo
Covers: PAY-R15, PAY-R16, PAY-AC10, PAY-AC31
Depends on: none
Touches: internal/stripepay (new), internal/stripepay/stripetest (new), internal/config, go.mod, AGENTS.md §3 and §4
Builder: adapter-builder · strict review

#### Why
Some of what we count on is only described, not shown, for Stripe as the seller. So each call is tried in a Stripe test account first, and what it answered becomes the Stripe our tests run against. Needs a test account of the owner. Design: §3, §5.

#### Rules
- What was tried, and what came back, goes into planning/research/phase-3-stripe.md without any key, account or customer id.
- A test never talks to the real Stripe.

#### Interfaces
Consumes: nothing
Produces: `stripepay.Client` with every call of `Till` (design §3); `News(body []byte, signature string) (News, error)`; `stripetest.New(t)`; `config.Hosted.StripeKey`, `StripeWebhookSecret`

#### Cases
CASES-T18

#### Criteria
- [ ] PAY-AC10
- [ ] PAY-AC31

### T19 · Email is a number, and an extra adds to a plan
Status: todo
Covers: PAY-R17, PAY-R18, PAY-AC17, PAY-AC18, PAY-AC19, PAY-AC20, PAY-AC22
Depends on: none
Touches: internal/plan, internal/service, internal/hosted, internal/broadcaster, internal/handler, internal/cli, e2e/support/hostedfolder
Builder: adapter-builder · strict review

#### Why
Today a plan says yes or no to emails. Sold for a price, they need a number, counted for every way an email about a message or to a waitlist goes out. An extra can be given by hand until payments are there. Design: §2, E15, E16.

#### Rules
- One place counts, for all ways of sending. A way added later that doesn't ask it fails a test.
- The word "extra" means only this from now on; the agreement with one customer becomes an exception everywhere.

#### Interfaces
Consumes: nothing
Produces: `plan.Plan.Emails`, `plan.Extra`, `plan.Effective(plan, extras, exception, now)`; `service.TakeEmail`, `GiveEmailBack`, `EmailsUsed`; tables `extras`, `subscription_extras`, `emails_used`

#### Cases
CASES-T19

#### Criteria
- [ ] PAY-AC17
- [ ] PAY-AC18
- [ ] PAY-AC19
- [ ] PAY-AC20
- [ ] PAY-AC22

### T20 · Plans and extras come from Stripe
Status: todo
Covers: PAY-R1, PAY-R2, PAY-R3, PAY-R4, PAY-AC1, PAY-AC2, PAY-AC3, PAY-AC4, PAY-AC5
Depends on: T18, T19
Touches: internal/pay (new), internal/service, internal/hosted, internal/cli, hosted.go, docs/hosted.md
Builder: adapter-builder · strict review

#### Why
The owner of the service sets names, prices and limits in Stripe. Formward takes them over, and never takes over a mistake. Design: §2, E12, E13.

#### Rules
- The guide says, step by step, how a product is set up in Stripe, with made-up numbers.

#### Interfaces
Consumes: `stripepay.Client.Catalogue` (T18); `plan.Extra` (T19)
Produces: `pay.ReadCatalogue`; `service.TakeCatalogue`; `plan check`; the plans on sale in order, for T22

#### Cases
CASES-T20

#### Criteria
- [ ] PAY-AC1
- [ ] PAY-AC2
- [ ] PAY-AC3
- [ ] PAY-AC4
- [ ] PAY-AC5

### T21 · What is paid is what counts
Status: todo
Covers: PAY-R7, PAY-R14, PAY-AC30, PAY-AC32
Depends on: T20
Touches: internal/pay, internal/service, internal/hosted, hosted.go, router.go
Builder: adapter-builder · strict review

#### Why
News from Stripe can come twice, late, in the wrong order or never. Whatever comes, the organization must end with what it paid for. Design: E1 to E4, E6, E14, E21.

#### Rules
- Only `Look` writes how a subscription stands. A test finds any other way.

#### Interfaces
Consumes: `Till`, `News`, `stripetest` (T18); the catalogue (T20)
Produces: `pay.Stands`; `hosted.Look(ctx, organization)`; `service.Settle`; `POST /stripe/news`; the nightly comparison

#### Cases
CASES-T21

#### Criteria
- [ ] PAY-AC30
- [ ] PAY-AC32

### T22 · Choose a plan and pay
Status: todo
Covers: PAY-R5, PAY-R6, PAY-R9, PAY-R23, PAY-AC7, PAY-AC8, PAY-AC9, PAY-AC11, PAY-AC12, PAY-AC15, PAY-AC40
Depends on: T21
Touches: internal/hosted, internal/handler, internal/roles, templates, static, e2e
Builder: screen-builder · strict review
Handoff: `plan.choose.three`, `plan.pay.first`, `plan.pay.waits`, `plan.pay.nothing`, `plan.pay.closed`, `plan.choose.done`, `plan.usage.admin`

#### Why
At a limit an owner could only write to us. Now "See plans" leads to a page, the page to the payment, and the payment back to the waiting messages. Design: E5, E7.

#### Rules
- Every "Ask us for more" becomes "See plans" for owners where Stripe is set up; without it nothing changes.

#### Interfaces
Consumes: `Look`, `Till.Checkout` (T21, T18)
Produces: the pages under `/o/{org}/admin/plan`; `roles.Pay`; the part that shows a price

#### Cases
CASES-T22

#### Criteria
- [ ] PAY-AC7
- [ ] PAY-AC8
- [ ] PAY-AC9
- [ ] PAY-AC11
- [ ] PAY-AC12
- [ ] PAY-AC15
- [ ] PAY-AC40

### T23 · Change it: more now, less later
Status: todo
Covers: PAY-R8, PAY-R10, PAY-R19, PAY-AC6, PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC21
Depends on: T22
Touches: internal/hosted, internal/handler, templates, e2e
Builder: screen-builder · strict review
Handoff: `plan.pay.change`, `plan.pay.down`, `plan.choose.unfit`, `plan.extra`, `form.notify.extra`

#### Why
A customer grows, shrinks, adds email and stops it again, and always knows before what it costs and when it begins. Design: E8 to E10.

#### Rules
- none

#### Interfaces
Consumes: `Till.Preview`, `Change`, `ChangeLater`, `KeepAsIs` (T18); the pages of T22
Produces: the extras on the plan page

#### Cases
CASES-T23

#### Criteria
- [ ] PAY-AC6
- [ ] PAY-AC13
- [ ] PAY-AC14
- [ ] PAY-AC16
- [ ] PAY-AC21

### T24 · Invoices, card, cancel
Status: todo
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
CASES-T24

#### Criteria
- [ ] PAY-AC23
- [ ] PAY-AC24
- [ ] PAY-AC25

### T25 · A payment fails, or is paid back
Status: todo
Covers: PAY-R12, PAY-R13, PAY-AC26, PAY-AC27, PAY-AC28, PAY-AC29
Depends on: T23, T24
Touches: internal/pay, internal/service, internal/hosted, templates, e2e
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
CASES-T25

#### Criteria
- [ ] PAY-AC26
- [ ] PAY-AC27
- [ ] PAY-AC28
- [ ] PAY-AC29

### T26 · Take everything with you
Status: todo
Covers: PAY-R20, PAY-AC33, PAY-AC34, PAY-AC35, PAY-AC41
Depends on: none
Touches: internal/takeout (new), internal/service, internal/hosted, internal/roles, templates, e2e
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
CASES-T26

#### Criteria
- [ ] PAY-AC33
- [ ] PAY-AC34
- [ ] PAY-AC35
- [ ] PAY-AC41

### T27 · Delete an organization
Status: todo
Covers: PAY-R21, PAY-AC36, PAY-AC37
Depends on: T21, T26
Touches: internal/orgs, internal/service, internal/hosted, internal/roles, templates, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: `org.delete`

#### Why
Leaving means that nothing stays behind, also when the service stops in the middle of it. Design: E18, E19.

#### Rules
- none

#### Interfaces
Consumes: the "Data" tab (T26); `Till.EndNow` (T18)
Produces: `orgs.Remove(id)`

#### Cases
CASES-T27

#### Criteria
- [ ] PAY-AC36
- [ ] PAY-AC37

### T28 · Delete your account
Status: todo
Covers: PAY-R22, PAY-AC38, PAY-AC39
Depends on: none
Touches: internal/service, internal/access, internal/hosted, templates, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: `account.delete`

#### Why
A person can go without asking us. Design: E17.

#### Rules
- Goes through what already happens when somebody leaves an organization, for each of theirs.

#### Interfaces
Consumes: nothing
Produces: nothing

#### Cases
CASES-T28

#### Criteria
- [ ] PAY-AC38
- [ ] PAY-AC39

### T29 · The whole of it, on both kinds of service
Status: todo
Covers: PAY-R24, PAY-AC42
Depends on: T25, T27, T28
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
CASES-T29

#### Criteria
- [ ] PAY-AC42
