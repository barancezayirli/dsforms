# Ready to launch: technical design

Status: Approved (owner, 2026-12-30)
Phase: 6 · Boards: `design/batch-6/` (the website), `design/batch-10/` (running the service, changed terms), `design/batch-2/` (`org.suspended`), `design/batch-4/` (`settings.analytics`) · Code map: auditor at bf6f70cb, 2026-12-30
The plan was approved as a whole; a choice that is not in §6 was the lead's proposal.

## 1. What changes, in one paragraph

The hosted program shows a **website** to whoever is not signed in: what Formward is, the plans as they stand in Stripe, how to host it yourself, and four **legal pages** whose text is complete. The owner of the service connects an agent to a **second MCP address** that no customer reaches: it looks things up, suspends and restores an organization, and prepares a deletion that only a person can carry out. **What people do** (a visit, a sign-up, a first form, a paid plan) goes to an OpenPanel of the owner's, by our own server. An install shows none of this and sends nothing, unless its admin turns on the weekly usage data. Every night the service compares **what was paid** with what each organization has.

## 2. Data model

In the main database of the hosted service. A database with forms, on both sides, gets `deliveries.waits_until`: when an email to a waitlist that was put off is tried again (decision 10).

| Table | Change |
|---|---|
| `organizations` | `suspended_at`, `suspended_why` (what the customer is told) |
| `service_log` (new) | when, who (a person, or which agent of whom), what, about which organization or account (its id), how it ended; the reason stands with the organization, since it is free text. Only ever added to; no name, address or message in it |
| `deletions_asked` (new) | what is to go, its id, the reason, who asked, until when, answered how and when |
| `owner_tokens` (new) | the tokens and connected apps of the service's owner, with their three permissions; a token of a customer is never looked for here, nor the other way |
| `terms_accepted` | the key becomes (person, version): one row for each, by a migration that keeps every row |
| `announcements`, `announced_to`, `announced_before` (new) | what many are told by email, whom of them and what became of each email, and what the program was started with before, so that only what is new is told |
| `owner_grants`, `owner_auth_codes` (new) | the apps that the service's owner let in, as a customer's are kept, in tables of their own |
| `deletion_letters` (new) | who is told of a deletion, and what became of each email; kept for 30 days |
| `counted_accounts` (new) | the number of an account in OpenPanel, how far its sign-up was told, and who said no |
| `counted_organizations` (new) | whether its first form and first message were told: so that "first" happens once |
| `paid_checks`, `paid_night` (new) | what differed between a payment and its organization, and that it was told; the last night that was compared |
| `daily` (new) | the numbers of a day, for "how is the service doing" |

In an install's file: the setting `usage_data` (off) and what was sent last.

An existing database gets the columns empty. The version before does not know a suspended organization and would open it again: the guide for the hosted service says so.

## 3. Modules

| Package | What it adds |
|---|---|
| `internal/website` (new) | the pages of the website and the legal pages, for the hosted program only. It gets the plans as values and asks nobody itself |
| `internal/legal` (new) | the four texts as files with a version, a date and what changed in a few words; fills in who runs the service from the settings, and refuses to start with a value missing. Everything the texts name as a number (days, limits) comes from the code's own value |
| `internal/service` | `Suspend`, `Restore`, `Suspended`; the log; asked deletions; first steps |
| `internal/ownermcp` (new) | the owner's MCP: its tools, its three permissions. Shares the library, the limits on tries and the sign-in of apps with the customers' one; no tool, scope or token of the one works at the other |
| `internal/usage` (new) | the events and their sending, for the hosted service. The only package that knows OpenPanel |
| `internal/weekly` (new) | the usage data of an install, for both ends: what a report is, its one list of features, its checking, and the sender of an install. It knows neither OpenPanel nor the store |
| `internal/hosted` | the front door asks for `suspended`; the pages of a deletion and of changed terms; the nightly look at what was paid |
| `internal/stripepay` | pausing and going on with a subscription |

**Access.** The website and the legal pages are open. `/service/…` and the owner's MCP open only for the account that `SERVICE_OWNER` names, whose address is confirmed; anybody else gets "not found". A deletion is carried out only from its page, by that person, signed in: no tool does it.

## 4. Behaviour at the edges

| | Case | What happens |
|---|---|---|
| E1 | `/` on the hosted service | signed out: the website. Signed in: the app, as today. On an install: as today |
| E2 | An install | has no website, legal, `/service` or owner's address: each answers "not found", and nothing in its pages or logs names one |
| E3 | The plans on the website | from the main database, as the page "Choose a plan" reads them, never from Stripe during a visit. Stripe away: the last ones. Nothing on sale yet: the page says that plans come soon, with "Start free" and "Host it yourself" and no price |
| E4 | Who runs the service: name, person or company, postal address, contact, the place whose law holds | each a setting of its own; changed there and started again, every legal page and every email of ours that names it has the new one. One missing or empty: the hosted program does not start and names the setting |
| E5 | A new version of the terms | told by email to every account 30 to 60 days before it holds, with what changes; from that day asked once at the next page of the app, before anything else; every way to leave stays open: "Export everything", leaving an organization or making somebody else its owner, ending a plan, deleting the organization and the account. Forms go on taking messages, agents and tokens go on working. A change of the privacy text alone is told, not asked |
| E6 | An organization is suspended | its forms and waitlists answer that the form is closed, and nothing is stored; its hosted form, freebie and thanks pages too; the page to leave a waitlist goes on working. Nobody opens its pages but `org.suspended`; its tokens and connected apps are refused with that reason. "Export everything" goes on for its owner, who can also leave it or delete it: deleting ends its subscription too, since the page to cancel is closed, and nothing is paid back by that. These two pages, the one of a person's account, the list from which whoever may delete forms deletes single ones, and the one to begin another organization stand by themselves as `org.suspended` does, without the menu; all but the last say that it is suspended, with a link back. A page of a website that was open before says the same as one that is opened now: closed, without "Try again" |
| E7 | What was under way when it is suspended | steps, emails and lists stop before the next one and wait; after "restored" they go on, but for a step that waited already when it was suspended and whose own last try has gone by since. A step that begins after that ("Not spam", "Try again") has all its tries, however old its message is. A step that was never tried and goes to an address that a visitor typed (a freebie, a waitlist with its confirmation) isn't done once its message is older than all tries last together (7 hours and 11 minutes): the run says "waited", and "Try again" does it. The confirmation of a sign-up on a website, which has no run, isn't sent then either, and they stay on the list. The organization's own places are told however late. Old messages are deleted as always |
| E8 | A suspended organization pays | nothing is charged while it is suspended. At Stripe a pause alone voids only the bills of a month (`research/phase-6-stripe-pause.md`), so suspending does four things, each tried again until it is done, and the log says what still waits: every running subscription is paused, also one that appears later; open payment pages and a change that waits for the bank are ended; an open bill is not tried again, by Stripe or by us; a payment that still came through is paid back. What was paid before is not paid back by itself. Our pause has a mark of ours in the subscription's metadata, set and taken away in the same request as the pause. A pause without it was set by hand at Stripe: it is left alone, and the program's log names it for whoever runs the service. Where a look at Stripe fails for whatever reason, also for good (a product that we don't know), the charges of the customer that we know are stopped all the same |
| E8a | It was late with a payment when it was suspended | its 14 days stand still, no try and no email about it. Restored: they go on where they stopped, the open bill, which is for the time before, is asked for again, and an email about it that waited for the mail server as it was suspended goes out then, with the last day of now |
| E8b | A smaller plan or an end was chosen for the 1st | happens as it was chosen. Ended: once restored it has the first plan. A dispute runs as in any other, and its emails go out too, since the bank has a last day for an answer |
| E8c | Restored | charged again from the next 1st. On a 1st itself the pause ends only when that day's bill is void, since Stripe would charge a bill that is still a draft. In a month that was not charged, a bigger plan is counted against the old one as in any month: a little in the customer's favour, once. The same whenever an open organization has a pause of ours at Stripe, whatever our log says: a request to pause that lands after the opening, or a `service.db` from a copy of before the suspension |
| E8d | Reading a paused subscription | it says that it is paused, wherever we read it: the month's end, the nightly comparison and the list of bills, where such a month stands as "Not charged" |
| E9 | Suspending twice, restoring one that is open, two at once | the same end, one email, the log has both. Who is told is settled at the deed: its owners of that moment, and nobody who becomes one later. The deeds are read from the log by themselves, however long it is. An answer to any email of the service itself goes to its contact address (`CONTACT_EMAIL`), not to the sender's |
| E10 | A deletion is asked for | nothing changes. The answer to the agent has a link; the page stands for a day. A second one for the same thing gives the same page. The numbers on the page are of the moment it is opened. A yes deletes the whole of it as it is then, also what came since; only another reason than the page showed is asked again |
| E11 | The organization still pays; the account is the only owner somewhere | the page says what to do first, in the words of today's pages |
| E12 | A text of a customer reaches the owner's agent (names of organizations, forms, people) | cut to its length, marked as written by a stranger, with no link that can be clicked; and no message, field, note or sign-up at all |
| E13 | Every tool call of the owner's agent, also one that is refused | in the log, with its end. The log can't be changed by a tool |
| E14 | A visit | sent by our server after the answer is on its way: the page and the host the visitor came from; for telling two visitors apart on one day, the address with its last part cut off and the browser without its small version, in the headers OpenPanel reads. With it goes our own number of that visitor for that day: a hash of the cut address, the cut browser and a secret of the day that is thrown away the day after. Two people behind one address with the same browser are one until one signs up. Never for `/f/`, hosted forms, waitlists, freebies or the app's own pages; never with a query string |
| E15 | A step (signed up, first form, first message, plan started, changed, ended) | sent with the visitor's number of the day of the sign-up, which is kept with the account (an organization's steps have that of whoever made it), and the plan's name; no name, no address, no text, and no number of an account or organization. A number that an account has already, a sign-up without a visit and an invite get one made up by chance. The browser named on a step is always the same made-up one, since OpenPanel drops the number of what looks like a server |
| E16 | OpenPanel is away, slow or not set | nobody waits for it: a short queue in memory, two seconds each, what does not fit is dropped and counted. An event is sent once and never again, since it would count twice. Not set: nothing is sent. Known and left: in an organization from before anything was counted, whose note of the first message fails, that step is never told; the hosted service begins with the count in it, so there is none |
| E17 | A browser that asks not to be tracked (`DNT`, `Sec-GPC`), somebody who pressed "Don't count my visits" on the privacy page (the one cookie of the website, set by that press), a known crawler | not counted; whoever signs up so has no number, and nothing of their account is sent |
| E18 | Usage data of an install | off. Turned on: once a week the version, how many forms and messages, which features are on; the page shows exactly the last one sent. No number of the install, no address kept. Turned off: at once |
| E19 | What was paid differs from what is there | one email to the service's contact, with the organization's number and what differs; told once for each difference, again only when it changes. A month that is over is held beside what the organization had at its end. Nothing is changed by itself. Known and left: a payment that was right, was undone by hand at Stripe in the last hours of its month, whose news were lost and whose night failed, isn't judged again |
| E20 | Sign-up and an invite | the terms are accepted with a tick; the privacy page is linked beside it, not agreed to. The email that confirms the address has the terms in full, so that everybody has a copy |
| E21 | An organization on hosted writes to a waitlist | the email names it and its postal address, beside the link to leave the list. It is asked for once, before the first such email, by whoever sends it; without one nothing is sent. On an install the field is there and may stay empty |
| E22 | Another company begins to help run the service | every owner of an organization is told by email 30 days before; the list on the page is that of the settings that are on |
| E23 | Somebody reports a form | an address on "Acceptable use"; what the owner decides goes to the customer with the reason, and how to object, as in `email.service` |
| E24 | Who can sign up | everybody. The website is in English, prices are in the one currency of the Stripe account's plans, and no page is written for one country |

### What the four texts say

Written in plain words, by the lead, from the program and the research; each point is held as E4 and LCH-AC3 say.

| Page | Points |
|---|---|
| Terms | who runs the service and how to reach them; what a plan gives; free and paid, each month until cancelled; cancelling at any time, free, before or after a renewal; who sells (Stripe) and what is paid back; what happens over a limit; what may change, how and when it is told; when we may suspend and how to object; who owns the messages; what we answer for, without excluding what can't be excluded; ending and taking the data along; the law and courts of the operator's place, and that a consumer keeps the rights of their own country. No forced arbitration, no ban on reviews |
| Privacy | who is in charge; what is kept about an account, why and on what ground; what is kept for a customer; cookies (signing in, not being counted); how visits are counted and how to refuse; who else gets it, by name; that it may be kept in other countries; how long, for each kind; the rights and how to use them; how to complain, to us and to an authority; what happens after a leak |
| Acceptable use | what a form may not be used for; the rules for writing to a waitlist: a yes from each person, a true sender, a postal address; how we look (the filter, numbers, reports) and who decides; how to report a form |
| Who is responsible | the customer decides, we keep it for them; the contract for that: only on their word, secrecy, how it is kept safe, helpers and how a new one is told, help with requests, a leak told at once, deleting and giving back, proof on request |

## 5. Risks

| Risk | How we know | What then |
|---|---|---|
| A way to be charged while suspended is overlooked | T60 tried the pause on Stripe's test clock (2026-12-30): it voids the bills of a month and nothing else, so E8 closes the others one by one, and each has its test on the made-up Stripe | what came through is paid back |
| OpenPanel joins a visit with what comes days after it only by a number of our own | tried with the real 2.3.0 (`planning/research/phase-6-openpanel.md`) | the funnel is grouped by profile, 720 hours wide and not split; the guide says so |
| An update or a restore of OpenPanel drops the time after which visits go | tried | the guide has the lines to run after each, and the check |
| A place forgets that an organization is suspended | a test walks through every route, tool, runner and night job there is, so a new one fails until it is judged | – |
| A legal text says something the program does not do | every sentence about the product names the test or line that holds it, in a list beside the text; a number in a text comes from the code | – |

## 6. Decisions

| Decision | Choice | Who |
|---|---|---|
| Where the website lives | in the hosted program | (owner, 2026-12-30) |
| Counting visits and use | OpenPanel, on a server of the owner's; without a cookie, so no cookie notice | (owner, 2026-12-30) |
| Deleting for the owner's agent | a person says yes on a page; suspending, restoring and other limits at once | (owner, 2026-12-30) |
| Plans and prices | stay in Stripe; the agent gives an exception until a day | (owner, 2026-12-24 and 2026-12-30) |
| Legal texts | written here, complete, nothing left open in them | (owner, 2026-12-30) |
| Who runs the service | in settings, name and address too, easy to change from a person to a company | (owner, 2026-12-30) |
| A suspended organization | is not charged | (owner, 2026-12-30) |
| Customers from everywhere | nobody is kept out, and no market is addressed apart; prices in dollars | (owner, 2026-12-30) |
| Nightly look at what was paid | yes | (owner, 2026-12-29) |

## 7. Still open

Nothing.
