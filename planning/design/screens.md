# Screens

Every screen Formward has or will have, in ten batches. All are drawn: pictures in `batch-1/` to `batch-10/`, and every one can be opened with [`sketch/`](sketch/README.md). It comes from [`features.md`](../features.md): every feature that shows something has its screens here.

- **Now:** `live` is in the app today, in the Nocturne design, and gets the new look. `grows` is live and gains something new. `new` is not in the app yet.
- **Where:** `both`, `hosted` or `self-hosted`. A self-hosted install never shows a hosted screen or a link to one.
- **For every screen,** besides the states listed: light and dark (owner, 2026-12-21), phone and desktop width, a long name or message, something failed to load, and working without JavaScript.
- **For every hosted screen and every feature a plan can switch off:** what each role (owner, admin, member) sees, and the state "not in your plan".

## Batch 1: the look and daily use

Sets the colours, type and parts every later batch uses.

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `shell.nav` | Move around: places with counts, search, who is signed in, sign out; on hosted, the current organization | open, narrow, phone menu; default password warning; a notice; some data missing | both | grows | F5, F7, F18, F29 |
| `shell.parts` | The parts: buttons, fields, tables, cards, tags, panels, confirmations, empty places | each part's normal, hover, focus, disabled, error | both | grows | F27 |
| `auth.signin` | Sign in: name or email, password, forgot password on hosted | empty, wrong, locked for a while, signed out but not fully | both | grows | F19, F28 |
| `home.overview` | What happened: messages over time, accepted and held, top spam reasons, rate limits, by form, latest | filled, first day with no form, no messages, 7, 30 and 90 days | both | live | F5 |
| `forms.list` | All forms: name, where it notifies, total, unread, held, a small chart | filled, none yet, form limit reached | both | grows | F3, F32 |
| `forms.inbox` | A form's messages: sender, preview, tags, date; pick many, filter by tag, export | filled, none yet, some picked, unread, hidden text found, filter finds nothing | both | grows | F6, F8, F47 |
| `forms.message` | Read one: fields, reply, delete, next and previous, spam check, tags, what the actions did | plain, was held then restored, hidden instructions, actions done, action failed with retry, freebie sent | both | grows | F6, F26, F40, F41, F47 |
| `search.results` | Find a message in every form | nothing typed, results, nothing found | both | live | F7 |
| `spam.quarantine` | Review held messages: list, score, what they wrote, each reason; not spam, delete, block, allow, empty | filled, one open, empty | both | grows | F9, F61 |
| `spam.rules` | Block list, allow list, own keywords, how strict | filled, none yet, a rule that can't match, bad value | both | live | F10, F11 |
| `error.pages` | Page not found, something went wrong | each one | both | live | F27 |

## Batch 2: accounts, organizations and paying

All new, and all hosted.

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `auth.signup` | Create an account: email, password, accept the terms | empty, errors, email already used | hosted | new | F28 |
| `auth.verify` | Check your email, send it again; then verified | waiting, sent again, verified, link too old | hosted | new | F28 |
| `auth.forgot` | Ask for a reset link | empty, sent | hosted | new | F28 |
| `auth.reset` | Choose a new password | empty, errors, done, link too old | hosted | new | F28 |
| `org.create` | Name an organization, the first time and later | first time, another one, errors | hosted | new | F29 |
| `org.switch` | Change organization, from the menu | one, several, an invite waiting | hosted | new | F29 |
| `org.settings` | Name, your own domain, branding, data, delete | owner, admin, member | hosted | new | F29 |
| `org.members` | People and their roles, invites waiting | only you, several, invites waiting, user limit reached, change a role, remove | hosted | new | F30, F32 |
| `org.invite` | Invite by email with a role | empty, errors, sent | hosted | new | F30 |
| `org.accept` | Accept an invite | signed in, no account yet, another account, too old | hosted | new | F30 |
| `plan.usage` | The plan, what it includes, how much is used | far from a limit, near, over, an exception for this organization | hosted | new | F31, F32 |
| `plan.choose` | Compare plans, upgrade or downgrade | upgrade, downgrade that no longer fits, confirm, done | hosted | new | F34 |
| `plan.billing` | Payment method, next payment, invoices, cancel | paying, free, cancelled and running to its end, no invoices | hosted | new | F34 |
| `plan.failed` | A payment failed: what happens next, and fix it | notice, page, fixed | hosted | new | F34 |
| `limit.reached` | Which limit, and how to upgrade; one shape used everywhere | forms, users, submissions, a feature not in the plan; someone who can't upgrade | hosted | new | F32 |
| `limit.waiting` | Messages over the limit, kept for a month, and when they go | some waiting, close to going, released after an upgrade | hosted | new | F32 |
| `org.export` | Export everything | ready to ask, being made, ready, failed | hosted | new | F35 |
| `org.delete` | Delete the organization, and what goes with it | confirm by typing the name, still has a paid plan, done | hosted | new | F35 |
| `account.delete` | Delete your own account | confirm, you are the only owner somewhere | hosted | new | F35 |
| `org.suspended` | The organization is suspended, and who to contact | owner, member | hosted | new | F54 |
| `email.account` | One layout: verify, reset, invite, limit near and reached, payment failed, export ready | each email, light and dark | hosted | new | F33 |

## Batch 3: setting up a form

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `form.new` | Create a form: name, where to notify; your own HTML or a ready-made form | empty, errors, limit reached | both | grows | F3, F43 |
| `form.settings` | Everything about a form in sections: basics, fields, spam, actions, freebie, embed, delete | saved, errors, delete confirm | both | grows | F3, F11, F13 |
| `form.connect` | The address and a ready snippet; came from Formspree? | your own HTML, no page set for after the submit, copied | both | grows | F1, F2, F46 |
| `form.fields` | Which fields it accepts, which are required, the trap field's name | accept anything, a list, errors | both | new | F56 |
| `form.actions` | What happens after a submit, in order | none, several, one off, one failing | both | new | F36 |
| `form.action` | Add or edit one: webhook, Slack, sheet, Twenty, waitlist, page to land on; only for some tags; test | pick a kind, each kind's fields, errors, test worked, test failed | both | new | F14, F36, F38, F39, F47 |
| `connect.twenty` | Connect Twenty, and choose which field goes where | not connected, connected, connection lost, fields to choose | both | new | F37 |
| `connect.slack` | Connect Slack, pick a channel | not connected, connected, connection lost | both | new | F38 |
| `connect.sheet` | Connect a sheet, pick it | not connected, connected, connection lost | both | new | F38 |
| `form.freebie` | Give a file or a link, and write its email | none, a file, a link, file too big, email sending not set up or not in the plan | both | new | F41 |
| `form.recipients` | Who got the freebie | none yet, filled, an email that failed | both | new | F42 |
| `form.embed` | Set up the ready-made form with a live preview, copy the code | preview light and dark, copied | both | new | F43 |
| `public.form` | The ready-made form, on someone else's site | empty, errors, sending, thank you, not accepting messages | both | new | F43, F45 |
| `public.thanks` | Thank you, with the freebie if there is one | plain, a file, a link, without the Formward name | both | grows | F2, F41, F45 |
| `email.message` | You have a new message | few fields, many fields, a long message | both | grows | F13 |
| `email.freebie` | Here is your freebie | a file, a link, without the Formward name | both | new | F41, F45 |

## Batch 4: settings

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `settings.users` | Who can sign in | only you, several, remove | self-hosted | live | F18 |
| `settings.newuser` | Add a user | empty, errors | self-hosted | live | F18 |
| `settings.account` | Change your password; on hosted, your email too | empty, errors, done | both | grows | F18, F28 |
| `settings.tokens` | Access tokens and connected apps: what each may do, last used, expiry | none, filled, just made and shown once, agents switched off, not in the plan | both | grows | F24, F25 |
| `settings.newtoken` | Make a token: what it may do, which forms | empty, errors, no forms yet, the new permissions | both | grows | F24, F58 |
| `settings.approve` | An app asks for access: who it is, what it may do; allow or deny | normal, not trusted, errors, which organization | both | grows | F25, F29, F58 |
| `settings.skills` | The ready-made skills, and how to add each to your agent | agents on, agents switched off | both | new | F48, F49, F50 |
| `settings.domain` | Your own domain: add it, what to set, check it | none, waiting, working, stopped working | hosted | new | F44 |
| `settings.branding` | Take the Formward name off | on, off, not in the plan | both | new | F45 |
| `settings.backups` | Download a copy, restore one | ready, file picked, restored, refused, failed and put back | self-hosted | live | F20 |
| `settings.analytics` | Send usage or not, and exactly what is sent | off, on, nothing sent yet, the first never left, the next one never left, nobody knows whether it arrived | self-hosted | new | F53 |
| `email.digest` | What was held today | a few, many | both | grows | F12 |

Sentences of `settings.analytics` that are newer than its first drawing, all (default):

- Under "Never sent", in every state: "We see the internet address it comes from, as with every request, and don’t keep it." (default)
- Nothing sent yet: "Nothing has been sent yet. The first one goes out within an hour." (default)
- The first never left, since no connection came about: "The last one couldn’t be sent. It is tried again within a day." (default)
- An earlier one left, and the next never did: the earlier one stays, with its day over it, and below it stands "The one after it couldn’t be sent. It is tried again within a day." (default)
- One left, and nobody knows whether it arrived: it is shown, with its day over it, and below it stands "We don’t know whether the last one arrived. It is tried again within a day." (default)
- The day of one that is not of this year has its year: "last sent, December 15, 2026". (default)

## Batch 5: waitlists

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `waitlist.list` | All waitlists and their signups | filled, none yet | both | live | F15 |
| `waitlist.new` | Create one: name, page after joining, confirmation email | empty, errors | both | live | F15, F16 |
| `waitlist.settings` | The same, with the snippet and delete | saved, errors, delete confirm | both | live | F15, F16 |
| `waitlist.people` | Signups with their position, export, remove | none yet, filled, some unsubscribed | both | grows | F8, F15, F57 |
| `waitlist.write` | Write to everyone, and what was sent before | empty, errors, confirm, email sending not in the plan | both | grows | F17, F57 |
| `waitlist.sent` | How a broadcast is going | sending, sent, some failed | both | live | F17 |
| `public.unsubscribe` | You have left the list | confirm, done, link not valid | both | new | F57 |
| `email.waitlist` | The confirmation and the broadcast, with the unsubscribe link | each one | both | grows | F16, F17, F57 |

## Batch 6: the website

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `web.home` | What Formward is, with real screens; start free or host it yourself | one page | website | grows | F51 |
| `web.pricing` | The plans side by side, as they are in Stripe, and questions people ask | one page | website | new | F51 |
| `web.selfhost` | Hosted or your own server, side by side, and how to install | one page | website | new | F51 |
| `web.formspree` | How to switch from Formspree | one page | website | new | F46, after launch |
| `web.legal` | One layout: terms, privacy, acceptable use, who is responsible for the data | each page | website | new | F52 |
| `web.dont-count` | From the privacy page: a button that leaves your visits out. Made in phase 6 in the look of `web.legal`, without a drawing | before, after, where no visit is counted | hosted | new | F53 |
| `web.cookies` | Not needed: visits are counted without a cookie (owner, 2026-12-30: OpenPanel) | – | – | dropped | F52 |

## Batch 7: the small states of organizations and limits

What batch 2 left out (spec organizations, D18). Until there are payments, a limit says "Ask us for more".

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `role.no` | What your role does not open or do | a page, an action after the role changed | hosted | new | F30 |
| `confirm.link` | A link from an email does nothing until its button is clicked | a new account, a new address | hosted | new | F28 |
| `org.accept.full` | An invite to an organization with no free place | one | hosted | new | F30, F32 |
| `org.leave` | Leave an organization | the question, as the only owner, done | hosted | new | F30 |
| `limit.waiting.waitlist` | Sign-ups over the limit | some waiting | hosted | new | F32 |
| `limit.release` | "Not spam" when the month is full, and a held message over the allowance | one, many, hidden | hosted | new | F32 |
| `email.new` | A new address, "you have an account already", and emails about new messages | confirm it, to the old address, exists, notify | hosted | new | F13, F28 |
| `form.notify` | A form's address that has not said yes yet; on a phone the button stands under the text | waits | hosted | new | F13 |
| `confirm.link.notify` | Emails about new messages, for somebody outside of the organization | the question, after the yes | hosted | new | F13 |

## Batch 8: extras and the payment itself

Status: Approved (owner, 2026-12-24). What batch 2 left out or drew otherwise. Plans, extras and prices are read from Stripe, and a card is typed on Stripe's page only. Names, prices and numbers in the pictures are made up.

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `plan.extra` | Something added to any plan for its own price; email is the first | off, on, add, just added, stop, running to its end, all used | hosted | new | F34 |
| `form.notify.extra` | A form of an organization without email | one | hosted | new | F13, F34 |
| `plan.choose.three` | Choose a plan, with the extras under it; in the place of `plan.choose.upgrade` | one | hosted | new | F34 |
| `plan.pay` | Before and after the payment page, a change with a known card, a smaller plan | first, waits, nothing paid, Stripe closed, change, down | hosted | new | F34 |
| `plan.billing.extra`, `plan.failed.pay` | Invoices with an extra, and a failed payment with no card field; in the place of `plan.billing.paying` and `plan.failed.page` | one each | hosted | new | F34 |
| `plan.usage.admin` | The plan for somebody who can't change it | one | hosted | new | F34 |

## Batch 10: running the service, and changed terms

Status: Approved (owner, 2026-12-30). Only on the hosted service. The website of batch 6 was corrected with it: it names nothing that comes after the launch.

| Screen | For what, and what is on it | States | Where | Now | Features |
|---|---|---|---|---|---|
| `service.approve` | The service's owner lets an agent in with their password, and chooses what it may do | one, with errors | hosted | new | F54 |
| `service.delete` | A deletion an agent prepared, with what goes with it, its owners, and since when it is suspended; a person says yes with their password, or no without it | an organization, suspended with a plan that is paid, a wrong password, too many of them, the reason changed while the page was open, an account, still pays, an only owner, the account that runs the service by now, deleted, an account deleted, kept, too old and not answered, answered with a no, answered with a yes, not there any more | hosted | new | F54 |
| `terms.changed` | The terms have changed: what is new, and a box to accept | one | hosted | new | F52 |
| `waitlist.write.address` | The postal address that stands in every email to a waitlist, asked for the first time | empty, left empty | hosted | grows | F17, F52 |
| `email.service` | To the owner of an organization, with the reason | suspended, open again, deleted, an account deleted | hosted | new | F54 |
| `account.agents` | On the account page of the service's owner: the agents that run the service, and the end of each. Made in phase 6 in the look of the cards beside it, without a drawing | some | hosted | new | F54 |
| `email.service.agent` | To the service's owner: what may run it now, and where to end that | one | hosted | new | F54 |

## Without a design for now

- **Nothing to draw:** F4, F21, F22 and F23. F54 is used from an agent; its few pages are in batch 10, and what a customer sees is `org.suspended`.
- **Later:** redeem a code (F55), choose a language (F59), more switching guides (F60).
