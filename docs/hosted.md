# The hosted mode

One program serves many organizations, each with a database of its own. Whoever runs
Formward for themselves needs none of this.

## Settings

`HOSTED_DIR` turns the mode on. It is the folder that holds every database, and it
takes the place of `DB_PATH`, which must not be set beside it. The program does not
start until all of these are set, and it names everything that is missing at once:

| Setting | What it is |
|---|---|
| `HOSTED_DIR` | The folder for the main database and one for each organization. Make it first (`mkdir -m 700`): a path that is not there is refused, so that a disk that isn't mounted never starts an empty service |
| `SECRET_KEY` | Signs what a browser is given back: `openssl rand -hex 32` |
| `BASE_URL` | The address people reach the service at, with `https://`. Only `http://localhost`, `http://127.0.0.1` and `http://[::1]` are taken without. Nothing stands after the host but a port and one `/` |
| `SMTP_HOST`, `SMTP_FROM` | The mail server and the sender: nobody can sign up without email. `SMTP_PORT`, `SMTP_USER` and `SMTP_PASS` as for an install |
| `SERVICE_NAME` | Who runs the service, as the [legal pages](#legal-pages) name them, such as `Ada Example` |
| `SERVICE_KIND` | `person` or `company` |
| `SERVICE_ADDRESS` | Where they get post, on one line, such as `1 Sample Street, 00000 Exampletown` |
| `SERVICE_LAW` | The place whose law holds, such as `Nowhereland` |
| `SERVICE_CURRENCY` | The currency of the smallest sum that is answered for, three capital letters such as `XTS` |
| `HELPER_SERVER` | The company whose server it runs on: `name \| place \| what for \| messages`, such as `Sample Servers \| Farland \| the computer it all runs on \| messages` |
| `HELPER_EMAIL` | The company that sends the emails, written the same way |
| `HELPER_OTHERS` | The other companies that help, written the same way with `;` between, each ending in `messages` or, where it comes near nothing that is sent through a form, `no messages`. Left out where there is none |
| `KEEP_BACKUPS_DAYS` | How many days a copy of the service is kept, from 7 to 3650. See [copying the service](#organizations-copying-the-service-and-putting-one-back) |
| `KEEP_LOGS_DAYS`, `KEEP_VISITS_DAYS` | How many days the lines of the log and the visits are kept, from 2 to 3650, as the page about privacy says. The program removes neither: keeping to it is yours to do |
| `CONTACT_EMAIL` | Where an owner writes who needs more than their plan has. The email to an old address, after an account got a new one, names it too |
| `OWN_ADDRESSES` | The service's own public addresses and ranges, separated by commas. No webhook or chat notice goes there, nor to any private or local network |
| `SERVICE_OWNER` | Optional. The email of the one account that may [let an agent run the service](#the-agent-of-whoever-runs-it). Something that is no address stops the start |

Each setting that the legal pages show is one line. A change holds from the next start.

With `https://`, every answer tells the browser to come with https alone for a year
(`Strict-Transport-Security: max-age=31536000`).

The other settings of an install hold too, but for `DIGEST_TO`, which is left out: it
would send what every organization holds to one address. Agents need `MCP_ENABLED=true`, and a
`BASE_URL` with `https://`.

Payments through Stripe take two more, both or neither. Without them the service runs
as before, with plans set by command.

| Setting | What it is |
|---|---|
| `STRIPE_KEY` | Stripe's secret or restricted key: it starts with `sk_` or `rk_`, then `test_` or `live_` |
| `STRIPE_WEBHOOK_SECRET` | The secret Stripe signs its news with: it starts with `whsec_` |

With only one of them, a value that isn't such a key or secret, or a blank anywhere in
one, the service does not start. It names the setting and never the value. With both,
plans and extras are set up in Stripe ([Selling plans through Stripe](#selling-plans-through-stripe)).

Once somebody pays, both settings have to stay. While an organization here has a
subscription that hasn't ended, or something is still to be ended or paid back at Stripe,
the service doesn't start without them: it says so, and how many organizations pay.
Put them back. To try something on a copy, start from a folder without subscriptions,
never from a copy of the live data.

## Legal pages

The service has four pages of its own: `/terms`, `/privacy`, `/acceptable-use` and `/data`
(who is responsible for the data). They are linked from the website, from signing up, from
an invite, from the page of an account and, the terms, from the email that confirms an address.
Their words come with the program; who runs the service, who helps and how long things are
kept come from the settings above. `TERMS_URL`, `PRIVACY_URL` and `TERMS_VERSION` are not
used any more: where one is set, the start says so, and the version of the terms in the
program is what an account keeps.

Read the four pages before you open the service: what they promise, you promise.

### When something changes

The service emails people by itself, within a minute of a start, each person once:

- **New terms** (another version in the program): everybody with an account, 30 to 60 days
  before their day, with the terms in full. From that day, and never sooner than 30 days
  after their email, each is asked to accept them before anything else of the app. Exporting,
  deleting, leaving an organization and signing out stay open.
- **"Acceptable use" and "Who is responsible for the data"** are part of the terms. A change
  of either needs a new version of the terms, with its `changed` line. The email then has the
  new text of each page that changed since the version that this person last accepted, and the
  page that asks links them.
- **Another text about privacy**: everybody with an account, to be read. Give it a `from` at
  least 30 days ahead. With less, the log says so as the service starts, and how many people
  were told too late. Whoever confirms their address afterwards is told then.
- **A company added under Settings** as one that helps: the owners of all organizations. The
  email says that it begins 35 days after the service first saw it, the same day for all.

A refused address is tried again at night, three tries in all. Then the log says how many
people could not be told, without an address. For new terms they are asked in the app all the
same, from the day they would have been if the first try had arrived.

### A text of yours to the owners

For a limit that goes down, or anything else that owners have to hear:

```
formward tell <file>
formward tell <file> plan=<plan>
```

The first line of the file is the subject, then an empty line, then the text. It goes to the
owners of all organizations, or of those on one plan, as you wrote it. Run again with the same
text, it reaches nobody a second time, and says how many could not be told.

## The website

At `/`, a visitor who isn't signed in reads the website: what Formward does, and at
`/self-hosting` how to run it on a server of one's own. Whoever is signed in gets the app at
`/`. `/robots.txt` lets search robots read those pages, the files they are made with and the
ready-made forms, which say themselves that they are not to be listed. `/sitemap.xml` lists
the pages. Every whole address in them is made of `BASE_URL`. An install has no website.

## Counting visits and use with OpenPanel

The service can tell an [OpenPanel](https://openpanel.dev) server of yours which pages of
the website were visited, and which steps an account took: signed up, first form, first
message, plan started, changed and ended. The service tells it from behind: no page loads
anything from there. No name, address, text of a message, query or id of an account is sent.

| Setting | What it is |
|---|---|
| `OPENPANEL_URL` | Where OpenPanel is: `https://` and a host, such as `https://stats.example`. On the service's own computer `http://localhost:` and a port will do |
| `OPENPANEL_CLIENT_ID` | The id of a client of it that may write |
| `OPENPANEL_CLIENT_SECRET` | That client's secret |

Set all three or none; with a part of them the service does not start. Without them
nothing is sent. An event is sent once and never again, since it would count twice: what
doesn't go through is lost, and the log says so.

This was tried with OpenPanel 2.3.0. How to install it is in
[its guide for version 2](https://openpanel.dev/docs/self-hosting/v2/deploy-docker-compose);
set the version there to 2.3.0. A newer version has another guide and was not tried.

Setting up OpenPanel: set `DISABLE_PING=true`, so that it sends no report of itself to its
makers. Make the first account at once, set `ALLOW_REGISTRATION=false`, make a project of the
kind "backend" and leave its allowed domains empty. The service only sends `POST /api/track`:
let only that reach it from outside, and nothing else of it.

Read the funnel (`screen_view`, which is a visit, then `signed_up`, `first_form`,
`first_message`, `plan_started`) grouped by profile, with a window of 720 hours and no
breakdown. Grouped by session, or split by a property, the way from a visit to a plan breaks
off: the steps after the visit carry no country, and a later one no source. In OpenPanel it
is a report of the kind "Funnel": set "Funnel Group" to "Profile" and "Funnel Window" to
720, and leave "Breakdown" empty.

**Where paying customers come from.** Don't split the funnel. Put a filter on its first step
alone, `screen_view`, such as `referrer_name` is `Google`: the funnel is then that of the
visitors from there, and each source has its own. A visit and a sign-up stand there as one
way only if both happen on the same day (by UTC) and the service was not restarted in
between. No cookie is set, so the next day the visitor is somebody new: their sign-up and what
follows are there, with no visit and no source. So each source's funnel shows those who signed
up on the day of their visit, and misses those who came back to do it. After the sign-up days
don't matter, but the funnel ends 720 hours after the visit. A source is the other website's
address: campaign tags in a link are not kept.

**What the other numbers hold.** The steps are sent by the service itself, as from a Linux
computer in no country. A step that comes more than half an hour after the one before opens a
session of its own, and an account with no visit counts as one more visitor. So read
visitors, sessions, countries, browsers and systems for the website alone: in the overview,
press "Filters" and, under "Origins", choose the address of your service. The steps have no
such address, so only visits are left.

A visit carries the visitor's address without its last part, and OpenPanel makes a place of
it: the country, and often the region or city.

A visitor is told apart for one day by a number made of the address with its last part cut
off and the browser's name. An account keeps that number, or one made by chance, for the
later steps. Nobody is counted whose browser asks not to be tracked, who pressed "Don't
count my visits" on the page about privacy, or who is a known crawler.

To stop counting an account that says no later, run this in the main database, with their
address. It works whether or not anything was noted of them, and twice does no harm:

```sql
INSERT INTO counted_accounts (user_id, refused, signed_up)
SELECT id, 1, 1 FROM users WHERE username = 'ada@people.example' COLLATE NOCASE
ON CONFLICT (user_id) DO UPDATE SET refused = 1;
```

OpenPanel has no setting for how long it keeps visits: it is set in its database, as
`KEEP_VISITS_DAYS` says for the page about privacy, and it has to be set again after each
update and after a restore, which can drop it. In its ClickHouse:

```sql
ALTER TABLE events      MODIFY TTL toDateTime(created_at)   + INTERVAL 395 DAY;
ALTER TABLE sessions    MODIFY TTL toDateTime(created_at)   + INTERVAL 395 DAY;
ALTER TABLE events_bots MODIFY TTL toDateTime(created_at)   + INTERVAL 395 DAY;
ALTER TABLE profiles    MODIFY TTL toDateTime(last_seen_at) + INTERVAL 395 DAY;
-- and each of its views, by the names this gives:
SELECT name, concat('.inner_id.', toString(uuid)) FROM system.tables WHERE database='openpanel' AND engine='MaterializedView';
ALTER TABLE `.inner_id.<…>` MODIFY TTL <event_date | created_at | date> + INTERVAL 395 DAY; -- toDateTime() around created_at
-- check: which tables have a limit (1) and which have none (0), and that no change is left failing
SELECT name, create_table_query LIKE '%TTL%' AS has_limit FROM system.tables
WHERE database='openpanel' AND engine LIKE '%MergeTree%' ORDER BY has_limit, name;
SELECT table, latest_fail_reason FROM system.mutations WHERE NOT is_done;
```

The 395 days are an example: put your own number. Everything with a visitor's number has a
limit then: `events`, `sessions`, `events_bots`, `profiles` and the tables named
`.inner_id.…`, which are behind the views. Those left without one (such as `cohort_members`,
`profile_aliases`, `cohort_metadata`, `groups`, `gsc_daily` and `self_hosting`) hold no
number of this service's visitors. After an update also drop the dated copies that it can
leave, such as `profiles_20260504`: they have no limit, and can hold numbers.

To remove the visits of one account, do it before the account is deleted, since its number
is deleted with it.

First stop counting the account, with the statement above, and wait a minute, so that nothing
more of it arrives. Then get its number from the main database:

```sql
SELECT c.number FROM counted_accounts c JOIN users u ON u.id = c.user_id WHERE u.username = 'ada@people.example';
```

Next, in a shell inside OpenPanel's Redis, put the number in the first line and run:

```bash
N=THE-NUMBER
redis-cli --scan --pattern "*$N*" | xargs -r redis-cli del
for key in $(redis-cli --scan --pattern 'session:wallclock:*'); do redis-cli zrem "$key" "$N"; done
redis-cli del bull:sessions:events
```

The last line removes Redis's list of what was just done, which OpenPanel begins anew. Do this
before the next step: a visit that is still open would otherwise be written down again up to
half an hour later.

Last, in the ClickHouse of OpenPanel, with the number in place of each `THE-NUMBER`:

```sql
ALTER TABLE events DELETE WHERE device_id = 'THE-NUMBER' OR profile_id = 'THE-NUMBER';
ALTER TABLE sessions DELETE WHERE device_id = 'THE-NUMBER' OR profile_id = 'THE-NUMBER';
ALTER TABLE profiles DELETE WHERE id = 'THE-NUMBER';
ALTER TABLE event_property_values_mv DELETE WHERE property_value = 'THE-NUMBER';
```

This also removes anybody who shared that number. Its copies and logs keep it until they are
gone.

After you turn OpenPanel off, the visits it took stay in OpenPanel, and the numbers stay
with the accounts. To remove them, delete the project in OpenPanel, and in the main
database empty the numbers. The rows stay, since they also keep who said no:

```sql
UPDATE counted_accounts SET number = '';
```

### Reports of installs

A Formward on somebody's own server whose owner turned its
[usage data](configuration.md#usage-data) on reports once a week to
`/usage/weekly` of the service. With OpenPanel set up, each report is one event,
`install_report`, with the version, the two numbers and the features. It has no
visitor's number, so it is found among the events and not among the visitors or
profiles.

The web server in front of the service sees the address that each request comes
from. Have its logs keep an address no longer than `KEEP_LOGS_DAYS`, which the
page about privacy says, and write none for `/usage/weekly`: that page says that
the address of a report is not kept.

## The first start

New organizations get the plan that is marked as the first one. Until there is one, the
sign-up page says that the service isn't open for new accounts yet, and it opens with
the plan, without a restart. The numbers here are made up:

```bash
formward plan set start name=Start forms=5 users=3 messages=500 held-days=14 \
  emails=200 agents=yes twenty=yes freebie=yes own-name=no first=yes
```

Run every command with the same settings as the service, inside the container for
example. The service can be running: a plan holds from the next request on.

## Plans and exceptions

```bash
formward plan list
formward plan set <plan> <setting=value>...
formward org list
formward org plan <organization> <plan>
formward org exception <organization> <setting=value>... until=<last day> why=<reason>
formward org exception <organization> none
formward org suspend <organization> why=<reason>
formward org open <organization>
```

| Setting | What it allows |
|---|---|
| `forms`, `users` | How many forms, and how many people with the invites that wait |
| `messages` | How many messages and waitlist sign-ups in a month. Held ones don't count, and as many of them can be read |
| `held-days` | How long a held message is kept |
| `emails` | How many emails go out in a month, about new messages and to the people on a waitlist, each to one address |
| `agents` | Access tokens and connected apps (yes or no) |
| `twenty` | Sending people to Twenty (yes or no) |
| `freebie` | Giving a freebie (yes or no) |
| `own-name` | Showing no name but the organization's own (yes or no) |

- `plan set` changes only what it names. A new plan needs every setting but `first`.
- It says how many organizations are over the plan now. Nothing of theirs is deleted:
  what is there keeps working, and they can't add more.
- What comes over the month's number is kept for a month and comes in when there is
  more room.
- `org exception` gives one organization more, or less, up to and including a last
  day, in place of what its plan has. Its reason stands in `org list`. It replaces the
  exception that was there, and prints which of its limits no longer hold.

With [Stripe set up](#selling-plans-through-stripe), `plan set` and `org plan` are
refused: plans are changed in Stripe. `org exception` stays.

## Suspending an organization

```bash
formward org suspend <organization> why=<reason>
formward org open <organization>
```

`org suspend` shuts an organization that must not go on. It deletes nothing, and
`org open` opens it again as it was. (`org restore` is something else: it puts a copy
back.) The reason is sent to its owners by email, so write it for them.

While it is suspended:

- Its forms, waitlists, hosted forms, freebies and pages of thanks answer that the form
  is closed, and nothing is stored. Visitors aren't told why. The link to leave a
  waitlist goes on working.
- Anybody who opens one of its pages is told that it is suspended. An owner is offered
  "Write to us" (`CONTACT_EMAIL`), "Export everything" and "Delete organization";
  anybody else reads which owner to ask. Owners and admins are also offered "Delete a
  form": a list of the forms, from which single ones are deleted with their messages.
  Everybody but its only owner can leave it, and everybody keeps their account and
  their other organizations.
- Its tokens and connected apps are refused, and no app can be connected. None is
  ended: they work again once it is open.
- Nothing runs for it: no step after a message, no email to a waitlist, no notice of a
  limit. A step that waited as the suspension began, and whose last try fell into it, is
  not done later; "Try again" at its message does it. Old messages are deleted as
  always. An email about a payment that was late waits until it is open.
- Nothing is charged. Its subscriptions are paused at Stripe, what was taken meanwhile
  is paid back, and a payment that was missing gets these days on top of its two weeks.
  A dispute runs on, and so do the emails about it.
- Its owner can delete it without cancelling first. What is left of a paid month is not
  paid back.

The command only writes in the database. The running service then pauses Stripe and
sends the emails, within about a minute, or when it is started next. Opened on the
1st of a month before 11:00 UTC, or while Stripe still has the month's bill as a
draft, it goes on being paused until that month has passed, so that it isn't charged.

The service marks each pause that it sets in the subscription's metadata
(`formward_pause`), and ends only those. A pause that you set by hand at Stripe stays,
and the service's log names it: end it at Stripe.

### The log

Each of these two commands is written into the log of the service, also one that
changed nothing, and so is what the service then did at Stripe, or that it still waits.
The database is `service.db` in `HOSTED_DIR`.
Lines are never changed or removed. No command shows it yet:

```bash
sqlite3 "$HOSTED_DIR/service.db" "SELECT at, did, about, ended FROM service_log ORDER BY rowid"
```

Going back to a version from before this one opens a suspended organization again,
since that version doesn't know of it. What was paused at Stripe stays paused.

## The agent of whoever runs it

With `SERVICE_OWNER` set, the account of that email, once it is confirmed, can let an
agent run the service. This is apart from the agents of the customers: it has its own
address, its own sign-in and its own permissions, and it needs neither `MCP_ENABLED`
nor `MCP_OAUTH`. An install has nothing of it.

Add `<BASE_URL>/service/mcp` as an MCP server in the app. It asks you to sign in and
to approve it with your password, and with what it may do. An email tells you that an
agent was let in:

| Permission | Tools |
|---|---|
| Look things up | `find_organizations`, `find_accounts`, `get_organization`, `service_status`, `look_for_misuse` |
| Stop and start | `suspend_organization`, `restore_organization`, `set_limits` |
| Ask to delete | `ask_to_delete` |

The agent is told to suspend, restore, change or ask to delete only an organization or
an account that you have named, to do what you asked and nothing in its place, and to
list and ask where you leave that open. Use a strong model for it: of the two that we
tried on 2026-12-30, Claude Sonnet 5.6 did each task as asked, while the smaller Claude
Haiku 5.5 at times said that the customer confirms a deletion, which only you can do, or
didn't open an organization again when it was first told to.

`find_organizations` searches names and members' emails. It also finds the organization
that a form is of, by the form's id or the address of one of its pages, and those alone
that use more than a limit of theirs (held messages count toward none). It and
`get_organization` say how the plan is had: free (a plan without a price), paid or
given; whether something is paid beside it; and what the organization is over. A deleted
form is only said to be deleted. An organization whose plan or limits can't be read in
the database is listed as `unreadable`, and the log says why; `get_organization`
refuses it.
`get_organization` has the limits that were set apart from the plan in `other_limits`.
`service_status` counts today, the last 7 days and this month. `look_for_misuse` names an
organization for its held messages only where half or more of at least 10 were held.

No tool returns what is in a message, or the address of somebody who sent one. Names
and emails that somebody else typed are marked as such for the agent. Suspending and
restoring are the same as [by command](#suspending-an-organization), and the reason is
refused where it has a link, an address or a domain in it. `set_limits` gives the organization other limits than its plan until a day,
as an [exception](#plans-and-exceptions) does; a new last day ends it early. It replaces
the ones that were there. It is refused where the organization would lose one that it has
now, unless the agent says `drop_others`, which it is to do only where you have said so.

The numbers of a day and of a month are counted by UTC days, and begin when you upgrade to a
version that has this: nothing from before is added up. Messages count held ones,
and a payment that failed counts on the day it failed, also when it was paid later.

No tool deletes anything. `ask_to_delete` answers with the address of a page, open for a
day, where you delete the organization or the account with your password, or keep it.
Only you can open it. The page says what goes with it and who owns it. The deletion goes
as when its owner does it: what is paid has to be cancelled first, unless the organization
is suspended, and the account of an only owner is not asked for: the agent is told which
organizations come first (only their number where it may not look things up). The owners, or the person, are sent
your reason by email. The terms promise the owners notice before you delete their
organization: write to them first.

Each use writes one line into [the log](#the-log), also one that was refused. Where
the line can't be written, nothing is done.

Disconnect an agent on your account page. Without `SERVICE_OWNER`, or when the account
behind it is deleted or gets another email, the address is gone and every agent has to
be approved again.

## Selling plans through Stripe

The names, prices and limits of what you sell are set in Stripe, and Formward takes
them over. Every number and price below is made up.

### 1. A key

Set `STRIPE_KEY` to a secret key, or to a
[restricted key](https://docs.stripe.com/keys#limit-access). A restricted key needs
these rights:

- **to read** products, prices, charges, disputes, payment intents and the payments of
  invoices;
- **to write** customers and their balance, payment pages (Checkout sessions),
  subscriptions and their schedules, invoices and invoice items, refunds, and the
  customer portal, for which the program makes a setting of its own: the page where a
  card is changed.

It changes nothing in your products and prices. A restricted key has not been tried
against Stripe: `formward plan check` shows only that products and prices can be read.
Make a whole payment in test mode before you rely on one.

Try everything with a key of Stripe's test mode first. News of the test mode is
refused with a live key, and the other way round.

### 2. The products

In Stripe's Dashboard, make one product for each plan and each extra, with:

- **a name**, as customers are to read it;
- for every one that costs something, **a tax code** that
  [Managed Payments takes](https://docs.stripe.com/payments/managed-payments), set in the
  product's tax settings in the Dashboard. A free plan needs none;
- **exactly one active price**, recurring each month, one whole sum, with **tax included**
  ([tax behaviour](https://docs.stripe.com/tax/products-prices-tax-codes-tax-behavior)
  "inclusive"), in the same currency as all your others;
- **[metadata](https://docs.stripe.com/metadata)**, which are its settings. A product
  without `formward` in it is left alone.

For a plan:

| Setting | Value |
|---|---|
| `formward` | `plan` |
| `first` | `yes` on exactly one plan, which costs 0: new organizations get it. On the others leave it out, or `no` |
| `place` | a number: the lower it is, the earlier the plan is listed. With the same place the cheaper one is first |
| `forms`, `users` | how many forms and how many people |
| `submissions` | how many messages and sign-ups in a month (`messages` in the commands) |
| `held_days` | how long a held message is kept, up to 3650 |
| `emails` | how many emails in a month |
| `agents` | `yes` or `no` |
| `twenty`, `freebie`, `own_name` | `yes` or `no`; one that is left out is read as `no` |

A plan needs each of these but `first`, `twenty`, `freebie` and `own_name`. An extra has `formward` set to `extra`, a
`place`, and one or more of `forms`, `users`, `submissions` and `emails`: what it adds.
It costs more than nothing, and at least Stripe's smallest sum, as every plan beside
the first does.

On a service that is older than `twenty`, `freebie` and `own_name`, update the
service first, then set them in Stripe: the version before refuses a list with a
setting it doesn't know. `formward plan check` names the plans that leave one out.

If you go back to the version before and forward again, look at `formward org list`:
an exception that was made or changed in between can carry the switches of the exception
it replaced for these three.

A plan that was made by command has `twenty`, `freebie` and `own-name` as `no` after the
update, until `plan set` names them.

For example, a first plan at 0 with `formward=plan`, `first=yes`, `place=1`,
`forms=3`, `users=2`, `submissions=70`, `held_days=9`, `emails=0`, `agents=no`; a plan
at 11 a month with `formward=plan`, `place=2`, `forms=13`, `users=12`,
`submissions=170`, `held_days=19`, `emails=40`, `agents=yes`; and an extra at 7 a
month with `formward=extra`, `place=1`, `emails=430`.

A setting with another name, a number that is not a whole one (`1,000`, `1.5`,
`unlimited`) or a value left empty is a mistake.

**To change a price**, take two steps, as Stripe never changes one: first add the new
price to the product, then archive the old one. In between the plan has two prices,
which is a mistake, so the old one goes on being asked. You are written to only if it
is still so a minute later.

### 3. The address for news

Add an [endpoint](https://docs.stripe.com/webhooks) in Stripe with the address
`<BASE_URL>/stripe/news` and these
[events](https://docs.stripe.com/api/events/types):

- what you sell: `product.created`, `product.updated`, `product.deleted`,
  `price.created`, `price.updated`, `price.deleted`
- what your customers pay: `checkout.session.completed`,
  `checkout.session.expired`, `customer.updated`, `customer.subscription.created`,
  `customer.subscription.updated`, `customer.subscription.deleted`,
  `customer.subscription.pending_update_applied`,
  `customer.subscription.pending_update_expired`, `invoice.paid`,
  `invoice.payment_failed`, `invoice.payment_action_required`, `invoice.voided`,
  `charge.refunded`, `charge.dispute.created`, `charge.dispute.closed`

Set
`STRIPE_WEBHOOK_SECRET` to the signing secret Stripe shows for that endpoint. Stripe
has to reach the address from the internet.

### 4. Two settings of your Stripe account

- **Switch on [Managed Payments](https://docs.stripe.com/payments/managed-payments).**
  Stripe is then the seller, and it adds and pays the tax. Without it no payment page
  opens.
- **Switch off Stripe's own emails about failed payments.** Formward writes to the
  owners itself and has the payment tried again when it says so. The program can't check
  this setting.

### 5. See that it is right

```bash
formward plan check
```

It reads Stripe and shows what would be sold, or every mistake with the product, the
setting and the value. It changes nothing and needs no database. Where `HOSTED_DIR`
has one, it also names a product that was sold as a plan and is an extra now, or the
other way round.

### What the service does with it

- It reads the list when it starts, within a minute of Stripe's news, and each night.
- **With one mistake nothing of the list is taken over**, also not what you changed
  rightly: what is sold stays as it was, and one email goes to `CONTACT_EMAIL` for
  each new mistake, once it is still there at a second look about a minute later.
- While Stripe can't be reached, the list stays as it was.
- A changed limit holds at once for everyone who has that plan. Nothing of theirs is
  deleted. A changed price is for new customers.
- **Before you set a lower limit in Stripe,** tell the owners with
  [`formward tell`](#a-text-of-yours-to-the-owners), at least 30 days ahead: the terms
  promise it, and the new limit holds at once.
- A product you archive is no longer sold. Who has it keeps it, and its limits are
  still read from it. Mistakes in an archived product don't count, so archiving a
  wrong one is how to give it up.
- Plans made with `plan set` before stay with whoever has them, and are not sold.

### Choosing and paying

An owner chooses a plan on the organization's plan page, with any extra, and pays on a
payment page of Stripe. No card is typed into Formward.

- The page before it names what is paid today, for the days left until the 1st, and
  every month. A month is paid on the 1st at 10:00 UTC.
- For one organization there is one payment page that can be paid. A new choice ends the
  page that was open.
- Back from the payment page the plan holds as soon as Stripe says so. Until then the
  page says that the payment is being confirmed.
- Where Stripe doesn't answer within ten seconds, no payment page opens, and the owner
  can try again. All else goes on.

### Another plan

An owner who pays already changes the plan on the same page. The price says which way
it goes.

- A dearer plan begins at once, with the card that is known. The page names what is paid
  today, for the days left until the 1st, and exactly that is taken. Where the bank says
  no, nothing changes and nothing is owed. Where the bank wants the owner to confirm the
  payment, a button leads to Stripe's page of it, and the plan begins once it is paid.
- A plan that costs the same or less begins on the 1st, and nothing is paid today. Until
  the month turns at 00:00 UTC, "Keep my plan" takes it back.
- A plan that has no room for the forms or people of the organization can't be chosen.
  The page says how many are to go. Nothing is deleted.
- While a month is unpaid, no other plan can be chosen.
- What was chosen is written down before Stripe is asked. A smaller plan, a
  cancellation and a change of which only the answer was lost are finished after a stop:
  one change, one payment. A bigger plan whose request never reached Stripe is not made
  up for: nothing is paid, the plan stays as it was, and it can be chosen again.
- An end that somebody set by hand at Stripe for a later month is not shown on the plan
  page. "Cancel" moves it to the end of this month, and "Keep my plan" then takes it
  away altogether.

### What a customer pays

- News is only a reason to ask Stripe how a subscription stands. The answer is what
  counts: news that comes twice, late, in the wrong order or not at all does no harm.
- A plan or an extra begins when Stripe says that it is paid, within a minute of the
  news. Messages that waited for room go to the inbox then.
- Each night Stripe's list of subscriptions is held against what is kept, so what never
  came as news is found by the next morning.
- Each night what was paid is also held against what each organization has. Where they
  differ you get one email a night, with a line for each organization by its number, as
  "paid Big and Email, has Small and Email". A line can also say what Stripe goes on with
  after this month, or that the subscription is paused at Stripe though the organization
  is not suspended, "paid nothing, has Small" where nobody paid for the month that is
  running, and that something was paid in a month that is over, which couldn't be judged in
  time: then nothing here says what there was in that month, as after a backup was put
  back. A difference is told once, and again if it comes back after it was right. Nothing
  is changed by it, at Stripe or here: look at the subscription and its invoices in
  Stripe. For this Stripe is asked at most 25
  questions a second (money that goes back is not held up), and what one night does not come
  to is done in the next.
- A message that has waited for a month is deleted only once that night's list of
  Stripe's subscriptions was read, and not for one that the list names and that
  couldn't be read, nor where news of it came that nobody has looked at. It is kept
  for another night, and after seven days of a list that couldn't be read you are
  written to.
- A smaller plan or an end that is set for the 1st begins at 00:00 UTC of it, also
  while Stripe can't be reached. A month that Stripe hasn't charged for yet goes on.
- Where one organization pays for two subscriptions, one stands: the one that is paid
  and goes on, then one that is paid and ends, then one that is late. The others are
  ended. Paid back, by the second, are the days that another one paid for and keeps,
  and the days after the end. You are written to.
- Where Stripe says that it doesn't have a subscription, nothing changes before a
  night's comparison has found the same, an hour later or more, on an account that has
  other subscriptions of yours. Where it says so of several organizations, or the
  account has none of yours, you are written to instead: see that `STRIPE_KEY` is of
  the right account.
- A subscription of an organization that its owner deleted is ended, without paying
  back. No other one is ended for having no organization here. For one with your plans
  or extras you are written to: see that `HOSTED_DIR` is the right folder, and cancel
  in Stripe what has no organization any more. What another business sells on the same
  account is left alone.

## After the sale

What an owner does and what happens by itself, with [Stripe set
up](#selling-plans-through-stripe). Only owners see and do any of it.

### Extras

An extra is added and stopped at any time. Added, it holds as soon as it is paid, and
today only the days left in the month are paid. Stopped, it works until the month ends.
On the first plan, where no card is known yet, adding one goes through the payment page.

### Card and invoices

The page "Payment and invoices" shows each invoice with its PDF, the card that is used
and the next payment. The card is changed on a page of Stripe: it has to be chosen there
for the plan and saved. Stripe's brand Link writes the receipts.

### Cancel and keep

Cancelling ends the plan and its extras with the month that was paid for. Until then "Keep
the plan" takes it back. In the first hours of the 1st, before the month is paid, a
cancel holds at once. Nothing is deleted: the organization is on the first plan.

### A payment that fails

- Nothing changes for 14 days. Each owner gets one email for that month, and every page
  says it.
- On day 7 the card is tried once more. "Fix payment" lets the owner change the card and
  pay at once, or confirm the payment where the bank asks.
- Paid within the 14 days, all stays as it was. Else the subscription is ended, the open
  invoice is closed, and the organization is on the first plan without extras.

You get no email about it.

### Money paid back by hand

Refunding in Stripe's Dashboard counts:

- **A whole month** ends what it paid for, at once.
- **The whole payment for a change** within the month (an extra, or a bigger plan) takes
  back that change alone.
- **A part** of either changes nothing.

### A plan or an extra changed by hand

Where you change somebody's subscription in Stripe's Dashboard, prorate from today, never from
the first of the month. From an earlier day Stripe works out the whole month anew, the plan
too, and what it adds for the next invoice looks like what Formward leaves when it takes a
change back: if that happens in the same month, those lines are deleted, yours among them.

### A dispute

A payment that a customer disputes with their bank is treated as one that failed, and
the owners get the email, the notice and the page saying that it is disputed.

- **A month:** 14 days, then the first plan.
- **A change alone:** after 14 days only that change goes, and the plan and extras from
  before it stay. Where the month is disputed too, the month's rule holds.
- **Won within the 14 days:** nothing changes.
- **Lost:** what it paid for is gone at once.
- **Won after the 14 days:** nothing comes back by itself, and the money stays with you.
  The owner can choose it again. Give the money back in Stripe if that is right.

### Emails to you

They go to `CONTACT_EMAIL`, each once. Every organization is named by its id, which
`formward org list` shows with its name.

| Subject | What to do |
|---|---|
| Something to mend in Stripe | Mend the product it names; `formward plan check` says whether it is right |
| Stripe doesn't sell a product | Give each product it names a tax code that Managed Payments takes, or see in the log what else Stripe refuses |
| Stripe's list couldn't be read for a week | See that Stripe can be reached and that `STRIPE_KEY` is right; the log says what is wrong |
| Stripe says that it has no such subscription | See that `STRIPE_KEY` is of the right account |
| Subscriptions of organizations that are not there | Start the service on the right data folder; cancel in Stripe what has no organization any more |
| A subscription that names no organization | End it in Stripe |
| A subscription for nothing that is sold here | End it in Stripe, or give its product the settings |
| A subscription was given to another organization | Nothing was changed at Stripe and nothing paid back: check there that this was meant |
| A subscription that was left at Stripe | A deleted organization's customer pays for another one too: look at it in Stripe |
| A second subscription was ended | Nothing: it says what was given back |
| A payment for nobody | Where it says that nothing was paid back, decide in Stripe whether to do that |
| Something is to be done by hand at Stripe | Do what it says in Stripe: Stripe refused it to the program, which doesn't ask again |
| A change could not be made | The owner reads it on the page of the plan |
| What was noted could not be put back | It is tried again until Stripe takes it or the owner chooses something else |
| A change was noted a month late, A plan was not kept in time, An extra was not kept in time | Stripe was away over the 1st. Nothing is paid back by itself: decide whether to |

## Emails of a month

A plan's `emails` is how many go out in one calendar month (UTC): the emails about new
messages, the confirmations of sign-ups and each email to a waitlist. The emails the
service sends for itself (sign-up, password, invite, limits, the link that asks an
address for its yes) are not counted.

- With all of them used, new messages and sign-ups still arrive, and no email is sent
  about them, also not later. Chat and webhook notices go on.
- An email to a waitlist stops at the last one and goes on by itself in the next month,
  or as soon as there are more.
- The owners are written to when four fifths are used and when all are.
- One that was surely not handed to the mail server is not counted.
- A plan with `emails=0` sends none, and asks no address for its yes.

A database from before gets 1,000 for each plan that had either of the two kinds of
email, and 0 for one that had neither. Set your own number with `plan set`.

## Everything of an organization as one file

An owner can prepare it under Organization, Data: a zip of files that a spreadsheet
opens, with the forms and their chosen fields, the actions after a submit and what
each did with each message, messages, held messages, freebies and who got them,
waitlists, sign-ups, filter rules, members, what was sent to waitlists, and which
connections there are (never their address or key). Of what waits, and of held messages over the
plan, it has the numbers alone. Webhook addresses, passwords, tokens and connected apps
are not in it.

- It is made behind the page, two at a time in the whole service. Whoever asked gets an
  email, and only an owner can download it.
- It is there for seven days after the day it was made, in UTC.
- The files are in `HOSTED_DIR/exports/`, for the account that runs the service alone.
  No copy of the service has them: after a restore an owner prepares a new one.
- A file needs as much free room as the organization's database takes, and 100 MB
  beside it. With less the page says that it stopped.

## Deleting an account

Somebody deletes their own account on the page of their account, or on "Name your
organization" when they are in none, with their password. The only owner of an
organization has to make somebody else an owner first.

- They leave every organization: their sign-ins, access tokens, connected apps, links
  and the invites they sent end at once. The last account of the service can go too.
- No message goes to their address from that moment. It is taken off the forms right
  after, and at night where that failed.
- The address can sign up again, as one that never had an account. An invite that
  somebody else sent to it stays.
- A copy of the service that was made before still has the account. Whoever puts the
  whole service back from one brings it back with its password, memberships and
  roles, and it has to be deleted again.
- An export that was prepared before names them among the members until it goes,
  seven days after the day it was made at the latest.

## Deleting an organization

An owner does it under Organization, Data, by typing its name. It can't be undone.
Something paid that goes on has to be cancelled first, except while it is
[suspended](#suspending-an-organization); what is left of a paid month is not paid back.

- From that moment nobody finds it: not its members, tokens or connected apps, not the
  visitors of its forms, and not whoever has an invite.
- Then its subscription is ended at Stripe, then its database and its export are
  deleted, then its rows of the main database. A step that fails, or a stop, is taken up
  again at the next start or night, with a line in the log.
- Stripe keeps its invoices, as the law asks.
- Copies that you made with `backup create` still have it until they are removed, by you
  or by a later copy once they are older than `KEEP_BACKUPS_DAYS`, and `org restore`
  refuses it. Putting the whole service back from such a copy brings it back.

## Organizations: copying the service and putting one back

With `HOSTED_DIR` set, the data is one main database and one for each
organization. There is no Backups page: the two commands below do it, with
`BACKUP_LOCAL_DIR` set.

```bash
formward backup create
formward org restore <organization> <folder or file>
```

`backup create` makes a folder `formward-backup-<date>-<time>` with `service.db`
and `orgs/<organization>.db`, as the service's own folder has them. It runs beside
the running service. The folder has that name only when all of it is on the disk.
It is called `not-whole-…` instead, the command ends with an error and the folder
stays until it is that old or you remove it, when an organization's database can't be read (the
others are copied, and each that failed is named with its reason) or a restore of
an organization was cut off (the command names it: run that restore again first).
An organization made while the copy ran may be missing, and the command names it.

After a whole new copy, and never while a restore is at work, the command removes the
copies, whole or not, that are older than `KEEP_BACKUPS_DAYS` by the date and time in the
folder's name. Some stay, however old:

- At least two whole copies: the new one and the newest whole one made at least 22 hours
  before it, or, without such a one, the newest whole one, of those with an organization of
  the new one where there is such a copy. Copies that are not whole don't count.
- One that has no organization in common with the new one, by the files in `orgs/`. It may
  be of another service, or be the last from before this service lost what it had. One
  without any organization goes.
- One that holds something the command did not put there.

The command names each that stays for one of the last two reasons, with the reason, and
ends with an error until you have looked at it and removed it or moved it away. A copy
dated more than a day after now is named in the same way, and never counts as the second
one: look at the clock. Give each service a `BACKUP_LOCAL_DIR` of its own.

While a restore or another copy is at work, the command says "No old copy is removed now:
a restore or another copy is at work." and ends without an error.

Where `KEEP_BACKUPS_DAYS` is missing or wrong, the copy is made, nothing is removed, and
the command ends with an error. The page about privacy says that copies are gone after
about that many days, so run the command each day, and remove any copy you keep elsewhere
in time.

Only the account that ran the command can read the copy. No session, token,
connected app, invite or link from an email is in it, and nothing of the news
Stripe sent. It does hold who each organization is at Stripe and what it has paid,
so that Stripe can be asked after a restore, with the card's kind, brand and last
four digits, and every submission, sign-up and password hash: treat it as the live
data.

### Putting one organization back

`org restore` puts one organization back from such a folder, or from its file
alone. `formward org list` shows the ids. The service can be running.

- **From the copy:** forms, messages, waitlists, filter rules and settings.
- **As they are now:** members, invites, plan, the counts of the months, tokens,
  connected apps, and every other organization.
- A form made since the copy is gone. A form that was deleted since is back, at
  its old address. If that address belongs to another organization by now, the
  form comes back without one: the command names it, and its page says so.
- Nothing that waited to be sent in the copy is sent: no email, webhook or chat
  notice. Nobody who has left the organization is written to.
- An address on a form of the copy is taken off where it is neither a member's,
  now or before, nor one from outside that was asked for its yes. So the address
  of an account that was deleted since does not come back. The command says for
  how many forms.
- A large organization takes minutes. Its visitors are asked to come again
  meanwhile, and whoever reads it sees what was there before. Nobody else waits.
- What was there before is copied into `BACKUP_LOCAL_DIR` first, and the command
  says where. The same command with that file takes the restore back. When that
  copy can't be made, nothing is replaced. `backup create` doesn't remove this file.
  Remove that file within the days of `KEEP_BACKUPS_DAYS`.
- A copy made by a newer version is refused. One made by an older version is
  brought up to date first; the file you give is only read. A copy with a value
  that does not fit its column is refused as damaged.

**If the command is stopped or fails**, run it again. It says which of three
things happened:

- *Nothing was changed.* The new run makes the restore.
- *The copy is in place* and what follows it is not done. The new run does the
  rest and stops there: it does not put the copy back a second time, so that what
  came in between stays. Run it once more if you do want that.
- *It is not known* whether the copy is in place, because the database can't be
  read. Run it again when it can.

**If the database file of an organization is gone**, run the same command: it
makes the whole database beside its place, then puts it there. Until then that
organization's visitors are asked to come again. The counts of the months come
from the main database. If the file went while the service ran, stop the service
first: it may still write into the file that is gone. A log left at that place
(`-wal` or `-journal`) stops the command: move it, and `-shm`, to another folder
and keep them.

**If the file is damaged** and the command can't copy what is there, stop the
service, move that file and what is beside it (`-wal`, `-shm`) to another folder,
and run the restore again.

What a killed command left, each a file with every message in it, is removed by
the next `backup create` or restore: in `HOSTED_DIR` and `BACKUP_LOCAL_DIR` an
hour later, in the computer's temporary folder, which other programs share, a day
later.

### Putting the whole service back

From a folder that `backup create` made:

1. Stop the service.
2. Move everything that is in `HOSTED_DIR` to another folder, the `-wal` and
   `-shm` files with it. Delete nothing until the service works again.
3. Copy `service.db` and the folder `orgs` of the copy into `HOSTED_DIR`. They
   must belong to the account that runs the service.
4. Before the service starts, take over from the database that you moved away what
   you suspended and opened since the copy was made, with its times. The copy
   doesn't know of it: whoever you suspended since would be open again, and nobody
   would be told. Whoever you opened since would be suspended again, and what they
   paid since would be given back.

   ```bash
   sqlite3 "$HOSTED_DIR/service.db" <<'SQL'
   .bail on
   ATTACH '/path/to/the/moved/folder/service.db' AS before;
   BEGIN;
   INSERT INTO service_log (at, person, agent, did, about, ended)
     SELECT at, person, agent, did, about, ended FROM before.service_log
     WHERE rowid > (SELECT COALESCE(MAX(rowid), 0) FROM main.service_log)
     ORDER BY rowid;
   UPDATE organizations SET (suspended_at, suspended_why) =
     (SELECT b.suspended_at, b.suspended_why FROM before.organizations b
      WHERE b.id = organizations.id)
     WHERE id IN (SELECT id FROM before.organizations);
   UPDATE organizations SET suspended_at =
     (SELECT CASE did WHEN 'suspend' THEN at END FROM service_log
      WHERE about = organizations.id AND did IN ('suspend', 'restore') AND ended = 'done'
      ORDER BY rowid DESC LIMIT 1)
     WHERE id NOT IN (SELECT id FROM before.organizations);
   COMMIT;
   SQL
   ```

   An organization or an account that was deleted since the copy is there again:
   delete it again after the start.

   Where that database can't be read any more, do it by hand before the start, with
   `formward org suspend` and `formward org open`, which work without the service. Whoever paid between the day you
   opened them and now gets those payments back: look at each in Stripe.
5. Start the service.

Everyone signs in again, agents and connected apps are connected again, and
invites and links in emails that are still out no longer work. What was still to
be sent when the copy was made is sent at the start, so it may arrive twice. A
`not-whole-…` folder lacks the organizations it named: put each back afterwards
with `org restore` from another copy.
