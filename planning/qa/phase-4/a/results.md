# QA round, phase 4, part A: what the steps after a submit do

Commit 5243ad85, the built program. Install on empty data, an install updated from release 1.3.0, and the hosted service on an empty folder. Posts were form posts from another origin with a stranger's field names, with and without `Accept: application/json` (the program takes no JSON body). Mail went to a local Mailpit; webhook, Slack and Discord to a small local receiver; Twenty was the made-up one of the tests behind a local relay; Stripe was the made-up one of the tests. Time that had to pass was passed with the clock of the browser tests (the build of `e2e/support/build.ts`, which was also the program that ran). The computer was busy.

| Criterion | What I did | What I saw | Result |
|---|---|---|---|
| AC2 | Opened "Add an action" | Email, Twenty, Slack, Discord, waitlist, webhook, page; no sheet (AC02-pick.png) | PASS |
| AC4 | Sent a message, moved Discord and the waitlist up, sent another | The receiver got the calls in the order of the list both times (AC04-*) | PASS |
| AC5 | A first webhook that never answers, then a webhook and Slack; five posts, and five to a form with no steps | Answer in about 1 ms in both; the other two steps arrived 5 s later (AC05-hang.txt) | PASS |
| AC6 | A held message (repeat sender), then "Not spam", again from a stale second tab | Nothing while held; after it each step that was on ran once; "Already restored" (AC06-*) | PASS |
| AC7 | Hosted: room for one message, sent three, then more room by exception | Two waited; once freed, each had email, waitlist number and freebie once (AC07-freed-message.png) | PASS |
| AC8 | 1.3.0 with email, webhook and page; started this version on its data | Three steps in that order; same recipient, webhook body keys, page and `_redirect` rule. The email has the new name and layout (AC08-*) | PASS |
| AC9 | Switched Discord off, sent a message | Discord got nothing; still listed as off (AC09-*) | PASS |
| AC10 | Install: agent and CSV export. Hosted: member's pages, member's agent and CSV, owner's "Export everything" | No webhook, Slack or Discord address and no key; the export says "set" (AC10-*) | PASS |
| AC12 | Webhook server not listening for 10 minutes (clock), then started | Done at the third try by itself (AC12-*) | PASS |
| AC13 | Three failed steps, "Try again" on the second, again from a stale tab | One call, to that step only; "It was sent before." (AC13-*) | PASS |
| AC14 | Kill -9 during a step; stop in order during a step; 30 posts and kill -9 a second later | Nothing lost; only the 8 steps under way at the kill went out twice, with the same `formward-run` (AC14-stops.txt) | PASS |
| AC16 | A new person's message | One contact with name, address, company and a note (AC16-twenty.txt) | PASS |
| AC17 | A second message of the same person; a contact with a first name and no company | A note added, the empty company filled, nothing else changed (AC17-twenty.txt) | PASS |
| AC18 | The answer of Twenty lost after contact, company, note and link, one per try (clock) | One of each after the fifth try (AC18-*) | PASS |
| AC19 | Ended the key, sent two, connected with a new key, pressed the button | Form, Twenty's page and message said so; "Try 2 messages again" saved both; a second press had nothing to do (AC19-*) | PASS |
| AC20 | 40 messages at once, restarted the program in the middle (real time) | At most 60 calls in any minute; all 40 saved (AC20-burst.txt) | PASS |
| AC48 | Hosted: set up with Twenty, freebie and own name, then the plan without them; sent a message; gave them back | Each says it is not in the plan, with "See plans"; Twenty and freebie "Not in your plan"; the name shows again; steps, freebie and the name switch are kept (AC48-*) | PASS |
| AC49 | Hosted: inside addresses in many spellings on webhook, Slack, Discord and Twenty; then written into the database and called | Refused at saving and at the call; no request arrived. A redirect from a public server was not tried: it needs one (AC49-*) | PASS |
| AC50 | Followed every link of the install, read its emails and the agent's tools; ran every kind of step | No plan named anywhere; all seven kinds arrived (AC50-install.txt) | PASS |

Beside the criteria, all as one would expect: empty and wrong addresses get their own error and keep the page; two email addresses in one field are refused; a test to an address that answers 500 says so and saves nothing; an action removed in one tab and saved in another says "This action is no longer there"; the list fits a 375 px screen (extra-phone-after.png).

E2E suite: not run (the lead runs it).
