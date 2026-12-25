# Phase 2 QA round, part B: plans, limits, background, webhooks, backups, the install

Commit c411be17. All data is made up, and so are all limits and plan names (Start, Big, Quiet).

## How it ran

- Hosted: the program built for Linux (GOTOOLCHAIN go1.25.4), in a container on 127.0.0.1:18920, its mail to a catcher on this
  computer. Containers that listened gave the webhooks a "public" address, private ones, a metadata one and the service's own,
  with a small name server of its own for the names (one changes its answer). The first sign-ups and the first run of the
  limits of AC18 were on the same build run natively.
- Self-hosted: the same commit, natively on 127.0.0.1:18921, on a copy of testdata/upgrade/v1.3.0.db with the settings of
  v1.3.0.env (addresses and paths changed, SMTP sign-in left out).
- Time was moved as the browser tests do it, by writing dates: the dates of messages (`held_at`, `held_until`,
  `waits_until`, `created_at`, and the old month's count where they moved into another month), an exception's last day, and
  `rounds.done_at` 25 hours back before a restart, so that the nightly round ran.

## Criteria

| ID | What I did | What I saw | Verdict |
|---|---|---|---|
| AC16 | `plan set` made the first plan and changed forms and messages while the service ran; opened pages | Sign-up opened without a restart; the next request showed the new numbers and offered or refused a new form (`ac16-*`) | pass |
| AC17 | `org extra` for Acme; read both organizations; usage far, near, over, with an exception; let an exception end | Only Acme changed; the four states show the numbers in force (`ac17-*`). Small differences from the drawing: see below. An ended exception no longer counts | pass |
| AC18 | Filled forms and users; opened the pages and sent the posts directly; as owner, admin; over after a smaller plan | "You use 2 of 2 forms / users", nothing made, forms kept receiving; an admin is told to ask the owner (`ac18-*`). Agents have no tool that makes a form or a person | pass |
| AC19 | Sent past the month's number by form post, and with a JSON answer, from another origin; a waitlist sign-up too | Thanked as before and stored; its text in no page, search, export, agent answer, email, chat post or log (`ac19-*`, `ac20-waitlist-waiting`) | pass |
| AC20 | Waiting page (some, close to deletion); gave more room in two steps | The oldest came in first, within a minute; one email and one chat post each, one confirmation to the sign-up (`ac20-*`) | pass |
| AC21 | 20 spam messages in a month of 5; page, agent, search, export; deleted two readable ones; "Not spam" seven times | 5 readable, the rest score only; deleting opened none; "Not spam" let in 5 and made the next ones wait (`ac21-*`) | pass |
| AC22 | A wave of 20 spam messages, then read the count | 0 of 5, and no email | pass |
| AC23 | Held ones 14 days and 13 days old, waiting ones a month and 27 days old, then the round; on the install 31 and 29 days | Hosted: the 14-day and month-old ones gone, the others there, and a new month freed none. Install: 31 days gone, 29 there (`ac23-*`) | pass |
| AC24 | Two owners; crossed four fifths and the limit; more messages, a restart, limits changed to and fro | Each owner got one "left" and one "waiting" email for that limit, none again | pass |
| AC25 | Organization on a plan without emails; messages, a waitlist sign-up, both webhooks, settings pages, forgot password, invite | No message email and no confirmation; chat and generic posts arrived; settings and "write to everyone" say so; account emails arrived (`ac25-*`) | pass |
| AC26 | A token and a connected app made before; then the plan without agents; consent page, a forced token post | Both refused ("Agents are not in the plan of this organization."), consent offers only "Don't allow", no token made; the page says why (`ac26-tokens`). Both work again on a plan with agents | pass |
| AC27 | Traffic on 20 organizations, the service killed (SIGKILL) 7 times in traffic and once while it let waiting ones in; counted rows, organization counts and main counts | Equal everywhere after traffic kills. After the kill during the letting in one main count was behind (152 rows, 130); after the nightly round all equal (`ac27-counts.txt`) | pass |
| AC28 | Generic webhook to numbers (loopback, private, link-local, metadata, IPv4 inside IPv6, own), names, a name that changes its answer, redirects (302, 307, 308, two steps) | No private, metadata, loopback or own listener got one request; the page says only "could not be delivered" (`ac28-*`) | pass |
| AC29 | Upgraded the 1.3.0 copy; 68 pages, emails, commands' help, agent tools and their answers, guides of an install | Data kept (old held ones swept, a waiting broadcast sent); no organization or plan named; answers differ only by time, my reading, and no webhook address for an agent (phase 1). Phase 1's tests: the lead's run | pass |
| AC30 | 200 organizations with a form each, traffic on 20 (40 at once), kills | 3,057 thanked, 0 missing, 0 twice; peak 156 MB and 686 open files after the first run (`ac30-verify.txt`). The full size is the lead's | pass |
| AC31 | `backup create` while messages arrived; deleted a form; `org restore` with the service running | The form and messages came back, later ones gone; members, invite, plan, counts, tokens as now; 201 other databases unchanged; no session, token or link in the copy (`ac31-others.txt`, `backup.txt`, `restore.txt`) | pass |

## Extra findings

1. A plan without agents: the token endpoint still answers a refresh with a new token, which `/mcp` then refuses.
2. `org list` still shows an exception that has ended, like one that holds, but for its date.
3. `settings.tokens` without agents says an agent can "set up your forms"; no agent tool makes or changes a form.
4. Against the drawings: the waiting messages are a banner and a table above the inbox, not a view headed "N messages are
   waiting"; "Counts start again on January 1." stands under the first bar, not under "What you use".

## E2E

Run by the lead.
