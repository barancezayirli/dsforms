# Ready to launch — Website, legal pages, usage numbers, running the service — Product Spec

**ID:** LCH
**Phase:** 6
**Status:** Approved (owner, 2026-12-30). **Scope:** what the hosted service needs before people can find it, trust it and be looked after. Defines desired behaviour, not implementation.
**Related:** `specs/organizations.md`, `specs/payments.md`, `design/batch-2/`, `design/batch-4/`, `design/batch-6/`, `design/batch-10/`, `designs/phase-6-ready-to-launch.md`

## 1. Purpose
The product is done, but nobody can read what it is, what it costs or what happens to their data, and whoever runs the service has no way to look after it but commands on the server. After this phase a stranger understands Formward from its website and can sign up with clear terms; the owner sees what people use, and runs the service from an agent that can't delete anything by itself.

## 2. Scope
### 2.1 In scope
- F51 website, F52 legal pages, F53 analytics, F54 running the service from an agent; a nightly look at what was paid (owner, 2026-12-29); a supported Go version.
### 2.2 Out of scope
- Switching from Formspree, yearly prices, Google Sheets, other languages, lifetime deal: after launch.
- Changing plans or prices from the agent: that is done in Stripe. Paying back: in Stripe.
- A page of numbers in the app for the owner: they are in OpenPanel and with the agent.

## 3. Definitions
- **The service's owner:** the one account that a setting of the hosted service names.
- **Suspended:** closed for a while by the service's owner, with a reason; nothing is deleted.
- **A step of use:** signed up, first form, first message, plan started, changed or ended.
- **Usage data:** the few weekly numbers an install may send, when its admin turned that on.

## 4. Requirements
**Website (F51)**
- **R1.** Whoever is not signed in sees on the hosted service what Formward is, its plans, and how to host it themselves; on a phone, in light and dark, and without a script. (F51)
- **R2.** The plans and prices shown are always those on sale in Stripe. (F51)

**Legal (F52)**
- **R3.** Terms, privacy, acceptable use and who is responsible for the data are complete, in plain words, and true of the program; each has a version and a date. (F52)
- **R4.** Who runs the service is changed in the settings alone. (F52)
- **R5.** Everybody with an account has accepted the terms in force; it is kept which version and when; a new version is told ahead and asked once; the privacy page is shown, not agreed to. (F52)

- **R17.** An email to a waitlist on the hosted service names the organization and its postal address. (F17, F52)

**Usage (F53)**
- **R6.** The owner sees in OpenPanel the way from a visit to a sign-up, a first form and a paid plan, without a cookie. So a visit is joined to a sign-up of the same day (UTC) only, and a restart of the service in between parts them; after the sign-up, days don't matter. (F53)
- **R7.** Nothing about a message, and nothing about who sends one, ever goes there; an account only as a number. (F53)
- **R8.** An install sends nothing unless its admin turned it on, and shows exactly what is sent. (F53)

**Running the service (F54)**
- **R9.** Only the service's owner can connect an agent for running it, and chooses which of three things it may do. (F54)
- **R10.** The agent finds organizations and accounts with their plan and use, sees how the service is doing and who misuses it, never what is in a message. (F54)
- **R11.** It suspends and restores an organization, at once, and the customer hears why. It gives other limits until a day, at once, and the customer sees them on the page of their plan. (F54)
- **R12.** Nothing is deleted until the owner said yes on a page, signed in. (F54)
- **R13.** Everything done by the owner or the agent is in a log that no tool can change. (F54)
- **R14.** A suspended organization takes in nothing, sends nothing and is not charged; its owner can still export everything. (F54)
- **R18.** While an organization is suspended, whoever may delete its forms can delete single ones. (owner, 2026-12-31) (F54)
- **R19.** An outside address that ended the emails of an organization is asked again at most once a day, and after three times without a yes no more. (owner, 2026-12-31) (F13)

**Payments**
- **R15.** Once a night what was paid is compared with what each organization has; a difference is told once. (F34)

**Self-hosted**
- **R16.** An install has no website, legal page, owner's address or word about any of it, but for the usage data setting and the postal address for emails to a waitlist, which may stay empty, and is otherwise the same after the update, but for what decision 10 names. (F51, F52, F54)

## 5. Acceptance criteria
**Website and legal**
- **AC1.** Home, prices and "Hosted, or on your own server" match `batch-6`, at three widths, light and dark, with real pictures of the app. (R1)
- **AC2.** A price changed in Stripe stands on the website without a release; with Stripe away the last one stays; with nothing on sale no price is shown. (R2)
- **AC3.** The four legal pages match `batch-6/web.legal` and are linked from the website, sign-up and the app; every sentence about the program is held by a named test or line. (R3)
- **AC4.** From a person to a company, with another address: settings changed, started again, every page says it; one missing and it does not start. (R4)
- **AC5.** A new version of the terms is asked once as in `batch-10/terms.changed`, by whoever signed up or was invited; who doesn't agree can export and leave. (R5)
- **AC16.** The first email to a waitlist asks for the postal address as in `batch-10/waitlist.write.address`; it stands in every email that is written to a waitlist; without it none goes out. The one that confirms a sign-up has it where it is given. (R17)
- **AC17.** The page of a suspended organization leads whoever may delete forms to a list of them, by itself like the other pages that go on; one deleted there is gone with its messages, the rest stays, and everything else stays closed. (R18)
- **AC18.** After a no the button sends one link in 24 hours and three in all; then the form's page says that this address is asked no more, and no button stands there. A yes begins it anew. (R19)
**Usage**
- **AC6.** With a real OpenPanel: a visit, a sign-up on the same day (UTC), a first form and a paid plan stand there as one way, also where days lie between the sign-up and what follows it. (R6)
- **AC7.** Of everything the service sends there in a full round of use, nothing holds a name, an address, a text of a message or a query. (R7)
- **AC8.** Usage data off and on match `batch-4/settings.analytics`; the page shows byte for byte what was sent. (R8)
**Running the service**
- **AC9.** Letting the agent in matches `batch-10/service.approve`; any other account, token or app gets "not found". (R9)
- **AC10.** A real agent answers "how is the service doing" and "who sends the most spam", finds a customer and tells their plan, and no answer holds anything from a message. (R10)
- **AC11.** Suspended and restored by an agent: the pages match `batch-2/org.suspended`, the emails `batch-10/email.service`; forms, tokens, steps, lists and charges stop and go on. (R11, R14)
- **AC12.** Deletions match `batch-10/service.delete` in every state; no order of calls, and no text of a stranger, deletes anything. (R12)
- **AC13.** The log has every call with its end, and no name, address or message. (R13)
**Payments and both**
- **AC14.** The three known differences, made by hand on the made-up Stripe, are each told the next night, once; where all is right nobody is named. (R15)
- **AC15.** An install after the update from the version before: every new address answers "not found", nothing is sent, all else is as it was, but for the two new settings of R16 and what decision 10 names. (R16)

## 6. Edge cases
The rules across several parts are in the design, E1 to E24.
