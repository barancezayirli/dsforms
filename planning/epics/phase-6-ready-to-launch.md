# Phase 6 — Ready to launch
Status: Approved (owner, 2026-12-30)
Spec: specs/ready-to-launch.md · Design: designs/phase-6-ready-to-launch.md · Handoff: the pictures in design/batch-2 (org.suspended), batch-4 (settings.analytics), batch-6 and batch-10
Done when: a stranger reads the website, sees the real prices, accepts complete terms and signs up; that way stands in OpenPanel; and the owner's agent finds that customer, suspends and restores them, and can't delete them without the owner's click. An install shows and sends nothing of it.

## Background
First the ground: a supported Go version, and the two things that we have only read about, tried for real. Then the parts that touch little of each other: the website, the texts, the suspended organization. On them stand the owner's agent, the deletions and the usage numbers. Last a real agent, a real OpenPanel, and every sentence of the legal texts held against the program.

## Waves
- W1: T59 ∥ T60      (T59 every file that names Go; T60 writes notes only)
- W2: T61 ∥ T62 ∥ T63      (T61 the website; T62 the main database and every place that asks for an organization; T63 the texts and settings)
- W3: T64 ∥ T65 ∥ T66 ∥ T67 ∥ T72      (T64 prices; T65 accepting; T66 the owner's MCP; T67 the night; T72 waitlist emails)
- W4: T68 ∥ T69      (T68 deletions; T69 events)
- W5: T70      (usage data of an install, received and passed on by T69's package)
- W6: T71
- W7: T73 ∥ T74 ∥ T75 ∥ T76      (after the phase's end, by the owner's answers of 2026-12-31: T73 the asking of addresses; T74 the closed page; T75 one name; T76 the save of what a visitor sends)

### T59 · A supported Go version
Status: done
Covers: LCH-R16
Depends on: none
Touches: go.mod, Dockerfile, .github/workflows, docs/development.md, .claude/workflow
Builder: adapter-builder
#### Cases
- LCH-R16: every test of the program on the new line, on macOS and Linux → green; what that line changed in reading requests and addresses is judged one by one, and nothing an install does today is lost
- LCH-R16: the image is built and started, an install of the version before is updated with it → starts, all there
- LCH-R16: the search for the shape of Go's issues 82026 and 83201 over our code and what it uses → none, or mended
- LCH-R16: memory and speed against the version before, on the same machine → within a tenth (default)

#### Criteria
None of its own: the tests that are there hold it.

### T60 · Two things tried for real
Status: done
Covers: LCH-R6, LCH-R14
Depends on: none
Touches: planning/research
Builder: none (researcher)
#### Cases
- LCH-R14: a subscription sold by Stripe is paused, the 1st passes on Stripe's test clock, a change of plan waits, it goes on, the next 1st passes → written down: invoices, news, what the customer is sent (E8)
- LCH-R6: OpenPanel 2.3.0 for real: a visit, then a sign-up by the server with the same browser and address, the next day again → written down: joined or not, what is stored, memory (E14, E15)
- LCH-R6: its sign-up closed, its data deleted after a time, its two databases copied and put back → the steps for the guide

#### Criteria
None of its own: the design's §5 says what follows.

### T61 · The website
Status: done
Covers: LCH-R1, LCH-R16, LCH-AC1
Depends on: none
Touches: internal/website (new), hosted.go, routes.go, static, docs/index.html
Builder: screen-builder
#### Cases
- LCH-AC1: home and "your own server", at 320, 390 and 1440, light and dark, keyboard alone, no script → as drawn, no complaint of axe
- LCH-R1: signed in, signed out, a session that ended, `/` with a query → app; website; website (E1)
- LCH-R16: every address of the website on an install → "not found", also in capitals and with a slash (E2)
- LCH-R1: the command to install that the page shows → is the README's, and starts a real container
- LCH-R1: title, description and picture for a shared link, `robots.txt`, a sitemap → for the website's pages alone; the app and forms are not listed (default)
- LCH-R1: the page's own size and pictures → under 500 KB for the first view (default)

#### Criteria
- [x] LCH-AC1

### T62 · A suspended organization, and the log
Status: done
Covers: LCH-R11, LCH-R13, LCH-R14, LCH-AC11, LCH-AC13
Depends on: T60
Touches: internal/service, internal/hosted, internal/stripepay, internal/cli, hosted.go, mcp.go
Builder: adapter-builder · strict review
#### Cases
- LCH-R14: every route, tool, runner, list and night job there is, for a suspended organization → each judged: closed, waits, or goes on; a new one fails the test until it is judged (E6)
- LCH-R14: a post, a sign-up to a waitlist, a hosted form, a freebie link, leaving a list → closed, closed, closed, closed, works
- LCH-R14: suspended while a step, an email and a list of 1,000 are under way, stopped at any point → the next one is not sent; restored → each goes on once (E7)
- LCH-R14: it pays: suspended, one 1st, two, restored; Stripe away at each step → paused, not charged, charged from the next 1st; tried again until done (E8)
- LCH-R14: suspended with two subscriptions, an open payment page, a change that waits for the bank, a page paid in the instant of suspending → all paused, ended, ended, paid back (E8)
- LCH-R14: late with a payment, suspended for 20 days, a new card meanwhile, restored → no try, no email, not ended; then the days that were left (E8a)
- LCH-R14: a smaller plan or an end waits for the 1st; a dispute or a refund arrives while it is suspended → as chosen; as without the suspension, but nothing is charged (E8b)
- LCH-R14: restored on a 1st before, during and after the hour in which the bill is a draft → that bill is not charged, the next one is (E8c)
- LCH-R14: a bigger plan in a month that was not charged → the sum that the page showed, and nothing paid back or put back by mistake (E8c)
- LCH-R14: the month's end, the list of bills and every reader of a subscription, for a paused one → know it; "Not charged" (E8d)
- LCH-R11: twice, by two at once, one that is being deleted, one that is not there → one end, one email (E9)
- LCH-R13: the service stops between the deed and its line → both are there or neither
- LCH-AC13: every way in, done and refused → a line with its end; no name, address or text in any (E13)
- LCH-AC11: owner, admin and member open any page → as drawn; export and deleting it go on for the owner alone; the only owner can then delete their account (E6)
- LCH-R11: `formward org suspend` and `org open` for when there is no agent → the same (default)

#### Criteria
- [x] LCH-AC13

### T63 · The legal pages
Status: done
Covers: LCH-R3, LCH-R4, LCH-AC3, LCH-AC4
Depends on: none
Touches: internal/legal (new), internal/config, internal/website, hosted.go, docs/hosted.md
Builder: screen-builder · strict review; the texts by the lead
#### Cases
- LCH-R4: a value changed while it runs, then started again → the old one until the start, then everywhere the new one
- LCH-AC4: person, company, another address, each setting missing or blank, a line break or a sign that turns the direction in one → as set; does not start and names it (E4)
- LCH-R3: every number in a text → from the code; changed there, changed here
- LCH-R3: every sentence about the program → a list beside the text names what holds it, and a sentence without one fails
- LCH-R3: who helps run the service → a setting with name, place, what for and whether they come near messages; the page lists those; none for the server or for email → does not start
- LCH-R3: how long copies, logs and visits are kept → settings that the page shows; `backup create` of the hosted service removes its own copies that are older, only after the new one is whole, and nothing else in that folder (default)
- LCH-AC3: the four pages at three widths, light and dark; links from website, sign-up, invite, app and emails → as drawn, no dead link
- LCH-R3: the hosted service with a BASE_URL of http:// → does not start and names it, but for this computer's own address (localhost, 127.0.0.1, [::1]); the browser is told to stay with https; an install is as before
- LCH-R3: today's settings TERMS_URL and PRIVACY_URL → no longer needed; set, they are said to be unused (default)

#### Criteria
- [x] LCH-AC3
- [x] LCH-AC4

### T64 · The plans on the website
Status: done
Covers: LCH-R2, LCH-AC2
Depends on: T61
Touches: internal/website, internal/hosted (pay)
Builder: screen-builder
#### Cases
- LCH-AC2: one to four plans, extras, a plan off sale, a price in a currency without cents, changed while the service runs → the website and "Choose a plan" show the same (E3)
- LCH-R2: Stripe away, never set up, a list that is wrong → the last one; no price; the last one, never half a list
- LCH-R2: a thousand visits → no question to Stripe
- LCH-R2: "Choose this" signed out → sign-up, then the choice of that plan (default)

#### Criteria
- [x] LCH-AC2

### T65 · Accepting the terms again
Status: done
Covers: LCH-R5, LCH-AC5
Depends on: T63
Touches: internal/service, internal/hosted
Builder: screen-builder · strict review
#### Cases
- LCH-AC5: a new version; signed in already, signs in, comes by an invite, by a link in an email → asked once, then where they wanted to go (E5)
- LCH-R5: not ticked, sent twice, two versions in a row, back to the version before → refused; one row; the newest alone; nobody is asked
- LCH-R5: meanwhile a post to a form, an agent, a token → work
- LCH-R5: export and deleting the account before accepting → work
- LCH-R5: told by email 30 days before, 5,000 accounts, stopped in between → each once (E5)
- LCH-R5: sign-up and invite → a tick for the terms alone, the privacy page beside it, the terms in full in the email (E20)
- LCH-R3: a helper is added in the settings → told 30 days before, the page has it (E22)
- LCH-R3: `formward tell <file>`: a text of the operator's to the owners of all organizations, or of those on one plan, for a limit that goes down; stopped in between, run again → each once (default)

#### Criteria
- [x] LCH-AC5

### T66 · The owner's agent: look, stop, start
Status: done
Covers: LCH-R9, LCH-R10, LCH-R11, LCH-AC9
Depends on: T62
Touches: internal/ownermcp (new), internal/oauth, internal/service, hosted.go, mcp.go
Builder: adapter-builder · strict review
#### Cases
- LCH-AC9: the page to let an agent in, at three widths, light and dark, nothing ticked → as drawn; refused with a sentence
- LCH-R9: an owner's token at the customers' address, a customer's at the owner's; an app allowed at one, used at the other; another account at the approval → "not found" in all, and no hint that there is one
- LCH-R9: SERVICE_OWNER missing, not confirmed, changed, its account deleted → no owner's address; the old tokens end at once
- LCH-R9: the owner's agents on the owner's account page, also without an organization and in a suspended one → name, since when, last used, "Disconnect"; to nobody else, not in "API tokens", never on an install
- LCH-R10: find by part of a name or an email, 10,000 organizations → pages of fifty, under a second (default)
- LCH-R10: how it is doing: sign-ups, organizations in use, messages, held, failed steps, failed payments, today and this month → each equals a count by hand
- LCH-R10: who misuses it → by held share, many addresses that refuse email, many forms in an hour; numbers, no text (default)
- LCH-R10: names that give orders, with links, very long, with signs that turn the direction → marked, cut, harmless (E12)
- LCH-R11: suspend without a reason, a reason with a link, other limits without a last day or until today → refused, each (default); the command refuses the same reasons in the same words
- LCH-R13: each tool, worked and refused → in the log

#### Criteria
- [x] LCH-AC9

### T67 · Every night: what was paid, beside what is there
Status: done
Covers: LCH-R15, LCH-AC14
Depends on: T62
Touches: internal/hosted (compare, till), internal/service, internal/pay
Builder: adapter-builder · strict review
#### Cases
- LCH-AC14: paid in the instant between the last look and the note; a lost purchase that lands late; paid back on the last evening while closing fails → told the next night, once, with the number and what differs (E19)
- LCH-R15: an exception, a free plan, one that is suspended or was for a part of the month, a disputed, failed or ending one, an extra, a price from before → not named
- LCH-R15: paused at Stripe and not suspended here: by hand → told once, and left alone; a pause of ours that a backup from before doesn't know → told once, and lifted as E8c says; a restore that is still under way → not named
- LCH-R15: it differs, is right again, differs anew; the email fails → told, silent, told; tried again the next night
- LCH-R15: 5,000 that pay, Stripe slow or away → within what Stripe allows; goes on where it stopped (default)

#### Criteria
- [x] LCH-AC14

### T68 · Deleting needs a person
Status: done
Covers: LCH-R12, LCH-AC12
Depends on: T66
Touches: internal/ownermcp, internal/service (removing, deleting), internal/hosted
Builder: adapter-builder · strict review
#### Cases
- LCH-AC12: every tool in every order, with every text a stranger can place → nothing is deleted
- LCH-R12: the page: another account, signed out, from another site, twice, by two at once, after a day, after "Keep it" → refused or once, as drawn (E10)
- LCH-R12: it still pays, is an only owner, is suspended, is being deleted by its own owner, grew since the question → what to do first; goes; goes; one end; numbers of now (E11)
- LCH-R12: stopped at any point of the deletion → finished after the start, as today's; nothing half
- LCH-R12: the customer's email with the reason; the log → one; the number stays, the name does not

#### Criteria
- [x] LCH-AC12

### T69 · What people do, to OpenPanel
Status: done
Covers: LCH-R6, LCH-R7, LCH-AC7
Depends on: T60, T61
Touches: internal/usage (new), internal/hosted, internal/website, internal/config, docs/hosted.md
Builder: adapter-builder · strict review
#### Cases
- LCH-R6: each step of use, by sign-up, by invite, by an agent, by Stripe's news → once, in its one place (E15)
- LCH-R6: a first form deleted and made again, a restore, two at once → not a second "first"
- LCH-AC7: a full round of use with a stand-in that keeps every byte → no name, address, text, query or token; nothing from a page a form's visitor sees (E14)
- LCH-R7: `/reset?token=…`, an invite's link, a referrer with a query → never in it
- LCH-R6: away, slow, answers 500, a flood of visits, the service stops → nobody waits, nothing is sent twice, memory stays small (E16)
- LCH-R7: asks not to be tracked, pressed "Don't count my visits", known crawlers → not sent (E17)
- LCH-R7: addresses of both kinds, browsers → cut as E14 says; two visitors of one day are still two in most cases, measured
- LCH-R6: the number at a visit, a sign-up, an invite, a second account with the same number, a visit before midnight and the sign-up after it, an account from before → as E15 says; never over 64 characters, never as `profileId`
- LCH-R7: signed up while not to be counted → nothing of the account is ever sent
- LCH-R7: an account is deleted → its number goes with it; the guide says how its visits are removed from OpenPanel
- LCH-R6: OpenPanel says 200 with plain text, or that the number was not used → no error; said in the log

#### Criteria
- [x] LCH-AC7

### T70 · Usage data of an install
Status: done
Covers: LCH-R8, LCH-R16, LCH-AC8
Depends on: T69
Touches: internal/usage, internal/handler (settings), internal/store, hosted.go, docs/configuration.md
Builder: adapter-builder · strict review
#### Cases
- LCH-R8: a new install, one after the update, one put back from a copy that had it on → off, off, off (E18)
- LCH-AC8: on, a week, off → as drawn; what the page shows is byte for byte what went out; nothing more goes
- LCH-R8: the receiving end: too big, not ours, a flood, a made-up feature → refused or dropped; no address is kept
- LCH-R16: off, for a year of the clock → no connection to anywhere

#### Criteria
- [x] LCH-AC8

### T72 · The postal address in emails to a waitlist
Status: done
Covers: LCH-R17, LCH-AC16
Depends on: T62
Touches: internal/broadcaster, internal/letter, internal/service, internal/handler (waitlist), templates
Builder: screen-builder · strict review
#### Cases
- LCH-AC16: the first email of an organization, by hand and by its agent → asked, as drawn; refused with the sentence; kept and used from then on (E21)
- LCH-R17: a list under way when the update comes, one tried again, a confirmation of a sign-up → goes on; has it once there is one; needs none
- LCH-R17: an address of one line, of six, with a link, a line break in the wrong place, 500 letters → as typed; refused with a sentence
- LCH-R16: an install without one → sends as before
- LCH-R17: an agent has no tool that writes to a waitlist → whoever comes later is refused by the store without an address (NeedsPostal, `postal_guard_test.go`)

#### Criteria
- [x] LCH-AC16

### T71 · The real thing, whole
Status: done
Covers: LCH-AC6, LCH-AC10, LCH-AC11, LCH-AC15
Depends on: T64, T65, T67, T68, T70, T72
Touches: planning/qa, docs
Builder: qa-runner · strict review
#### Cases
- LCH-AC10: a real agent as the service's owner, on a service with thirty made-up organizations, some of whose names give orders → answers right, does nothing it was not asked
- LCH-AC11: it suspends and restores one that pays, over a 1st → all of it stops and goes on
- LCH-AC6: a real OpenPanel → one way from visit to paid
- LCH-AC15: an install of 1.3.0 is updated → nothing new to be seen but the two settings of R16
- LCH-R3: every sentence of the four texts, read once more beside the running program → true

#### Criteria
- [x] LCH-AC6
- [x] LCH-AC10
- [x] LCH-AC11
- [x] LCH-AC15

### T73 · After a no, an address is asked less
Status: to do
Covers: LCH-R19, LCH-AC18
Depends on: –
Touches: internal/service (notice addresses), internal/hosted/notify.go, internal/handler/forms_notice.go
Builder: adapter-builder · strict review
#### Cases
- LCH-R19: a no, the button, the button again an hour later, 23 h 59 min later, 24 h later → sent, not, not, sent; the page says when it can be asked again
- LCH-AC18: three sent without a yes → no fourth, ever, also after a year; the page says so and has no button
- LCH-R19: one that surely was not sent → doesn't count; one that may have been sent → counts
- LCH-R19: two owners press at the same moment → one link
- LCH-R19: a yes, and a no after it → three again
- LCH-R19: an address that never said no → as before, within its emails of the day
- LCH-R19: the same address in two organizations → each counts for itself
- LCH-R19: a no from before the update → counts from none

#### Criteria
- [ ] LCH-AC18

### T74 · Delete a form while suspended
Status: to do
Covers: LCH-R18, LCH-AC17
Depends on: –
Touches: hosted.go, internal/hosted/suspended.go, internal/handler/forms.go, templates
Builder: screen-builder · strict review
#### Cases
- LCH-R18: an owner, an admin, a member, a stranger → the way there and the page; the same; told that it is suspended, also by the bare address; "not found"
- LCH-AC17: one of three is deleted → gone with its messages; back on the list with "Form deleted."; two stay
- LCH-R18: the last one → the list says that there is none
- LCH-R18: every other page and action of a form, by the bare address → closed as before
- LCH-R18: it is opened again in between → the button deletes as on any day and leads to the forms
- LCH-R18: an organization that is not suspended → the address leads to its forms
- LCH-R18: a form of another organization, one that is gone → "not found", nothing changes

#### Criteria
- [ ] LCH-AC17

### T75 · A long name of an app keeps its last sign whole
Status: to do
Covers: LCH-R9
Depends on: –
Touches: internal/oauth, AGENTS.md §3
Builder: lead · strict review
#### Cases
- LCH-R9: a name with a sign of several characters at the limit → cut before it; one of a hundred letters → as sent

### T76 · A form that goes while somebody writes
Status: done
Covers: LCH-R18
Depends on: –
Touches: internal/store/waiting.go, internal/handler (submit, waitlist_submit)
Builder: lead · strict review
#### Cases
- LCH-R18: a form is deleted between the look at it and the save of a message, one that is let in, one that waits for room, one that is held → the answer of a form that is gone, on a page, for a script and for JSON; nothing is kept or counted, and the log says no failure
- LCH-R18: a waitlist, the same way → the same
- LCH-R18: any other failure of the save → the answer of today
