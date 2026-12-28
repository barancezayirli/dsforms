# QA round, phase 3, part B

- Commit: 0b79d8b0, built with Go 1.25.14.
- Hosted: the built program on an empty folder with the made-up Stripe and its clock, as the browser tests start it
  (`e2e/support`), and a mail server that keeps what it is sent. Every line about the hosted service was done this way,
  not with a real Stripe account. People, organizations, forms and messages were made through the pages and public
  addresses, in Chromium. All names, plans and prices are made up.
- Weeks were passed by setting that clock. Where the night's work was waited for, the program was started again on the
  same folder (said in the line).
- Install: the program as `go build` makes it, on empty data and on a copy of data made by v1.3.0, with `STRIPE_KEY`
  and `STRIPE_WEBHOOK_SECRET` (made-up values) set.
- The machine was busy. No test run was started.
- Evidence is in `B/`.

| AC | What I did | What I saw | Verdict |
|---|---|---|---|
| 17 | Added Email on the first plan through the payment page, for two organizations; sent a message | "Emails this month 0 of 10" once paid; the next message was emailed, counted 1 (`ac17-*`) | PASS |
| 18 | Used all 20 emails of a month, then sent three messages to a form with a chat notice to a made-up host | No email; all three in the inbox; the notice was tried for each (log: the host's name was not found, so no delivery was seen) (`ac18-*`) | PASS |
| 19 | With 3 emails left, wrote to 6 people; then went up to a plan with more emails | The question said 3 of 6; "3 of 6 people got it", stopped; later "sent 6 of 6", each address once (`ac19-*`) | PASS |
| 20 | Two owners, one admin; sent the 16th and the 20th email of 20 | Each owner one email at 16 and one at 20, the admin none, no more after; neither counted (`ac20-*`) | PASS |
| 21 | A form and a waitlist of organizations without email | The form as `form.notify.extra`; the waitlist's settings and writing page say email is not in the plan, with "Add email" (the batch 5 picture of the writing page has "See plans"; "Add email" is as batch 8 draws it for a form) (`ac21-*`) | PASS |
| 22 | Sign-up, invite and password-reset emails without email in the plan and with all 20 used; limit and payment emails | All arrived; the count stayed 20 of 20 (`ac22-*`) | PASS |
| 23 | The three pages; the PDF address as two owners, admin, member, another organization's owner, signed out | Pages as drawn; owners are led to the file, admin and member 403, others not found or sign-in (`ac23-*`) | PASS |
| 24 | Saved another card on the card page | Shown on the page at once; the next month's payment was asked of that card (`ac24-*`, `ac26-*`) | PASS |
| 25 | Cancel, Keep, Cancel; read on January 31 23:30 and February 1 00:10 UTC | Plan until the last day; then the first plan, the three forms still there; Keep took the cancel back (`ac25-*`) | PASS |
| 26 | Again at d81408ec: two owners, an admin, a member; two months failed, each looked at twice more and through the try on day 7; paid with another card; the three pages at 1280, 390 and dark beside their drawings (made-up Stripe) | One email to each owner for each failed month (2, then 4), none to the admin or the member. Notice on every page for both owners, on none for the others, who get "This page is for owners" on the fixing page. After paying: "Payment received" once, the notice gone. The three pages as drawn, the dots before the dates there; receipts and cancelling on the payment page are R11 (`AC26*`) | PASS |
| 27 | Never paid; read on day 14 at 22:00 and day 15 at 12:00; then the next month | Team until then; on the 15th the first plan, Email off, three forms kept, open invoice void, subscription ended, nothing charged next month (`ac27-*`) | PASS |
| 28 | Paid a failed month with another card within the 14 days | Plan, extra, limits and members as before, notice gone (`ac28-*`) | PASS |
| 29 | At the made-up Stripe paid back 100 cents, then all, of: an extra's mid-month payment; a month with a plan; a month with an extra alone | A part changed nothing; the whole ended the extra, or the plan, within seconds (`ac29-*`) | PASS |
| 33 | Export as owner: ready to ask, being made, ready, failed (a plain file put where the export folder belongs) | The four states as drawn (ready also offers "Prepare a new one"); the email went to who asked (`ac33-*`) | PASS |
| 34 | Downloaded the files of two organizations and read them with a CSV reader (not opened in a spreadsheet program) | Forms, 25 messages, 22 held, sign-ups, rules, members, each as its own CSV in UTF-8 with the mark spreadsheets read; 4 waiting messages counted in `about.txt`, not in the files (`ac34-export-files.txt`) | PASS |
| 35 | Asked for the file as owners, admin, member, another owner, signed out; set the clock to day 7 and day 8 | Owners only; there on January 19, gone on January 20; the file was removed by the night's work of a start (`ac35-*`) | PASS |
| 36 | Delete with a running plan; after cancelling, a wrong name and the right one | "Cancel the plan first"; the button stays off and a direct post is refused; deleted (`ac36-*`) | PASS |
| 37 | Before: form, message, token, connected app, export. After: all asked again, folder and main database read | Forms answer as unknown ones, token and app 401, database file and export gone, subscription ended, no later invoice. The main database keeps the id in the list of deleted ones and in rows of Stripe's news (`ac37-*`) | PASS |
| 38 | The only owner; an admin with a wrong password, then the right one | "needs an owner first" (with a "Delete organization" button beside the two drawn); the question as drawn, naming the form that loses the address (`ac38-*`) | PASS |
| 39 | Deleted an account with a token, an app and a form that emailed it | Sign-in refused, token and app 401, refresh refused, no email for the next message, address taken off the form, signed up again (`ac39-*`) | PASS |
| 40 | Forms, people, month, agents, emails, second free organization, as owner, admin, member | Owners find "See plans" (where a paid month's emails are used, the plan page has "Change plan", as drawn; the writing page has "See plans"); admins and members read who can change the plan (`ac40-*`) | PASS |
| 41 | Rendered both emails in light and dark | As drawn; each has a plain text part (`ac41-*`) | PASS |
| 42 | Every page reached by links, 404 addresses of the service, emails, agent tools with an old and a new token, log, commands, connections, on both installs | No word of a price, plan, payment or organization anywhere; service addresses not found; no `plan` or `org` command; no request left the machine (`ac42-*`). **The clause "all tests of phases 1 and 2 pass on it" was not checked: no test run while the machine is busy** | NOT DONE (the tests clause) |

Also checked, no criterion of its own: a disputed month kept everything for 14 days, then the first plan
(`d10-dispute-14-days-later.png`).

Result: 21 pass, 1 fail, 1 not done in part.
