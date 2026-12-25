# After a submit: technical design

Status: Draft
Phase: 4 · Boards: `design/batch-3/` (`form.actions`, `form.action`, `connect.twenty`, `form.fields`, `form.freebie`, `form.recipients`, `form.embed`, `public.form`, `public.thanks`, `email.freebie`), `design/batch-4/` (`settings.branding`), `design/batch-5/` (`waitlist.people`, `waitlist.write`, `public.unsubscribe`, `email.waitlist`), `design/batch-1/message` · Research: `research/phase-4-twenty.md`, `research/phase-4-unsubscribe.md`, `research/phase-4-sheets-and-slack.md` · Code map: auditor at fe5f21fc, 2026-12-25
Every choice below is the lead's proposal (default) unless marked with the owner's date.

## 1. What changes, in one paragraph

Today a form has three settings for what happens after a submit: one email address, one webhook and one page. The sends of a message that just arrived are not written down, so one that fails is lost. In their place a form gets a list of **steps**, and every message that is let in gets one **run** for each step, written in the same transaction that lets it in. One worker does the runs, tries again what failed, and writes what came of it; the open message shows that. Email, Slack, Discord, webhook, Twenty, waitlist and the freebie's email are all kinds of a step, so each has history, tries and "Try again" without code of its own. Beside it: which fields a form accepts, a ready-made form for any site, the freebie, a link to leave a waitlist, and a switch for the Formward name.

## 2. Data model

All in a data file: an install's one, and each organization's own. Nothing new in the main database but three columns of `plans`.

| Table | Holds |
|---|---|
| `steps` | id, form, place in the list, kind (`email`, `twenty`, `slack`, `discord`, `waitlist`, `webhook`, `page`), on or off, target (the address, the page, the id of the waitlist), which field goes where (Twenty only) |
| `runs` | one for each message and step: kind and place as they were, state (`waits`, `done`, `failed`, `left_out`), tries, not again before, claimed until, what came of it in one short sentence, when. Goes with its message. Stays when its step is removed |
| `connections` | one for each kind (`twenty`): address, key, until when the key holds, since when, lost since when and why |
| `form_fields` | form, place, name, kind (`text`, `email`, `number`, `long`), required |
| `forms` (more columns) | `chosen_fields`, `trap` (default `_honeypot`), the ready-made form's title, button, thank-you text and colours, `steps_made` |
| `freebies` | one for each form: a link, or a file's name, type and size; the email's subject and text; since when |
| `freebie_files` | the bytes of the file, apart, so that no list reads them |
| `gifts` | who got a freebie: form, message, name, address, a random key (128 bits), shown on the page or not, until when the key works. The email's own state is its run |
| `waitlist_entries` (more columns) | `left_at`, `leave_key` (random, 128 bits, made with the first email to that person) |
| `settings` | name and value; the first is `show_name` |
| `plans` (main database) | `twenty`, `freebie`, `own_name`: yes or no |

**Existing data.** When a file is opened, each form with `steps_made = 0` gets its steps from its three old settings in one transaction: email, then Slack, Discord or webhook, then page. The old columns are emptied in it, so that there are never two truths, and `steps_made` becomes 1. A copy from an older version has no such column, gets it with 0, and is converted the same way when it is restored. What an older version still owed (an email or a chat notice of a message that was let in) becomes a waiting run. Messages from before have no runs.

**Files are in the database**, up to 10 MB for each form, because backup, restore, "Export everything" and deleting an organization know only data files. The restore takes 100 MB today; it takes what the disk has room for, and reads it to the disk, never into memory.

**Self-hosted and hosted** have the same tables. Only hosted has plan switches, counts emails, confirms outside addresses and keeps every call away from inner addresses.

## 3. Modules

| Package | What it adds or changes |
|---|---|
| `internal/store` | the tables above. `TakeSubmission`, `ReleaseHeld` and `ReleaseWaiting` write the runs in their own transaction. `DueRuns(now, after)`, `ClaimRun`, `RunDone`, `RunFailed`, `RunLeftOut`, `AgainRun`. They replace the ways, claims and tries on `submissions` |
| `internal/steps` (new) | the one that does runs: `Runner.Message(id)` right after a message is let in, `Runner.Due(now)` for the rest. It asks a `Doer` for each kind: `Do(ctx, Run, Message) Outcome`; `Outcome` is done, try later (not before), failed for good, or left out, each with its sentence. Decides order, claims, waits and when to give up |
| `internal/reach` (new leaf) | `Guard` and the transport, moved out of `webhook`, for every call to an address somebody typed |
| `internal/twenty` (new) | `Client`: `Check`, `Fields`, `Save(Person) (Outcome)`. Only it knows Twenty. On `reach` |
| `internal/twenty/twentytest` (new, tests only) | a Twenty that runs in a test, made from what a real one answered in T33: its limits, both shapes of its field list, a key that ended, a person deleted there |
| `internal/webhook` | a `Doer` for `slack`, `discord` and `webhook`; a webhook gets the head `Formward-Run`, the same for every try of one run |
| `internal/mail` | a `Doer` for `email` and the freebie; heads for leaving a list (`letter.Letter.Leave`), one place writes them |
| `internal/fields` (new leaf) | `Rules.Judge(posted) (kept, []Problem)`: what a form accepts, pure |
| `internal/handler` | the sections After a submit, Fields, Freebie and Ready-made form; Twenty; Branding; the public addresses below. `Telling` and `ways` go |
| `internal/plan`, `internal/pay`, `internal/service` | the three switches, read from Stripe's settings of a product as `agents` is; `InForce.Has(plan.Twenty)` is the one question |
| `internal/hosted` | the nightly round and the round every 45 seconds call `Runner.Due` in place of what they do now; the page that ends emails to an outside address |
| `internal/takeout` | steps (an address or key only as "set"), runs, fields, freebies with the file, who got one, who left |

**Addresses.** Public, found by the form's or waitlist's id as today, so that hosted knows the organization: `GET /f/{form}/form` (the ready-made form), `GET /f/{form}/thanks/{key}` and `/f/{form}/thanks/{key}/file`, `GET` and `POST /w/{waitlist}/leave/{key}`, `GET /embed.js`. All behind the visitor's rate limit. Only `/f/{form}/form` may stand in a frame of another site. In the admin: `/admin/forms/{form}/after…`, `/fields`, `/freebie`, `/ready`, `/admin/twenty`, `/admin/settings/branding`; `roles.Settings` for all of them, and `roles.Mark` for "Try again".

**The ready-made form** is a page of ours in a frame that `embed.js` puts in. The visitor's browser sends from our page to our own address, so no other site gets any right to read our answers. The frame tells the script its height and, when a page of the owner's own is to follow, that address; the script listens to our origin alone and goes only to `http` and `https`.

**Agents:** no tool can change a form today, and none is added: that is F58, phase 5. `get_submission` also says what each step did, without addresses or keys.

**Rules of `AGENTS.md` that change (decision record 0008):** the packages `steps`, `reach`, `twenty` and `fields`, and what they import; "whatever a path withholds, the path that reverses it delivers" is held by the runs from now on. No new library.

## 4. Behaviour at the edges

| | Case | What happens |
|---|---|---|
| E1 | A message is let in: on arrival, by "Not spam", or when a waiting one is freed | its runs are written in the same transaction, from the steps that are on at that moment. No way in can forget one |
| E2 | A message is held, or trapped | no runs. The visitor's answer is the plain thank-you page, as for an accepted one; with a freebie the page is plain too, and does not say why |
| E3 | The order | from top to bottom, one after another. One that failed or has to wait does not hold up the next. The visitor never waits for a run |
| E4 | A step fails | tried again after 1 minute, 10 minutes, 1 hour and 6 hours, then `failed` with "Try again". An answer that no try will change (an address that is gone, a key that is refused) fails at once |
| E5 | The service stops in the middle of a run | the claim ends after 10 minutes and the run is taken up again. An email that was handed over and never confirmed counts as sent, as today |
| E6 | One run done twice (its answer was lost) | Twenty: found by our own ids, nothing is doubled. Webhook: the same `Formward-Run`. Slack and Discord: may show a message twice; they have nothing against it |
| E7 | Two at once: a "Try again" while the worker is at it, or two clicks | one claim, one try |
| E8 | A step is changed, switched off or removed while a run waits | changed: the run uses what the step says now. Off or removed: the run is left out, and says so. What was done stays readable |
| E9 | A step is added | it runs for messages that come after it, never for older ones |
| E10 | A message is marked as spam while runs wait, and restored later | waiting runs are left out. "Not spam" makes them wait again; what was done is not done twice |
| E11 | A message or form is deleted | its runs, gifts and files go with it. A run that is under way ends, and writes nothing |
| E12 | The plan no longer has Twenty or the freebie, or email | the steps stay and say "Not in your plan". Their runs are left out for good, as emails are (PAY-E15). The Formward name shows again. Nothing is deleted |
| E13 | The plan can't be read | the run waits (PAY-E16) |
| E14 | An address inside our network, or one that leads there | refused on hosted when it is saved and again at every call; an install may call what it likes |
| E15 | Twenty answers that the key ended, was withdrawn or is unknown | the connection counts as lost: its page, every form with that step and "What happened next" say so. Runs fail at once and use up no tries. After connecting again one button tries all that were missed |
| E16 | Twenty says that the key may not do something | failed, naming the missing right. The connection is not lost |
| E17 | Twenty asks to slow down | not again before the time it names; one run at a time for each connection, and at most 60 calls a minute |
| E18 | The person is in Twenty already | found by address, in small letters. Only empty fields are filled; what a colleague wrote stays. Each message adds one note |
| E19 | The message has no address that can be read | a new contact, with an id made from the message, so that a second try finds it |
| E20 | The person was deleted in Twenty | made anew (from Twenty 2.59 on), or put back by older ones: Twenty decides |
| E21 | A name in one field | the first word is the first name, the rest the last name. One word is the first name |
| E22 | A company | an existing one of the same name, whatever the capitals, the oldest if there are several; else a new one. Only for a person who has none |
| E23 | What the visitor wrote goes into a note | as plain text: signs that Twenty would read as links or headings are made harmless |
| E24 | A waitlist step | the person joins with the message's address and name, and gets that list's confirmation. On it already: done, "already on the list". No address: left out. Left the list earlier: left out; only the person can come back |
| E25 | Does a person added by a step count towards the plan | no: the message counted already |
| E26 | A form accepts only chosen fields | the trap is judged first. Then other fields are dropped, and a missing required one or a value of the wrong kind is refused with 422, naming each field; nothing is stored, held or counted |
| E27 | What a field's kind means | Email: `sender.ReadAddress`. Number: digits with a sign, and a comma or point; kept as typed. Text: one line. Empty and only blanks count as missing |
| E28 | The trap field was renamed | only the new name traps. `_honeypot` stays a name that is never kept as a field |
| E29 | A freebie for a message that was let in later | by email only |
| E30 | The same address asks again | the page shows the freebie again; no second email, unless the owner presses "Send again". Capitals make no difference |
| E31 | What a visitor typed goes into the freebie's email | the name only, and only up to 60 signs without a line break, a slash or anything that reads as an address; else the greeting goes without it. Same rule for the waitlists' emails |
| E32 | A form with a page of the owner's own | visitors land there and get the freebie by email. Without email too, nobody gets it: the section says so |
| E33 | A freebie's key | works for 30 days, and as long as the freebie is there. After that the page asks to fill in the form again. "Send again" makes a new one |
| E34 | The file | always a download, never shown in the browser, with its type unread. Programs and scripts are refused; the page says to give a link instead |
| E35 | A ready-made form of a form that is not there | "This form is closed" |
| E36 | The site forbids frames or scripts of others | the form can't show; the guide says what to allow. "Open it" gives a page of its own to link to |
| E37 | A person leaves a waitlist | by the button on our page, or by the button of their mail program (RFC 8058): that one answers 200, without a question, a cookie or a redirect. Opening the link alone changes nothing |
| E38 | Who left | gets nothing more from that list, not even what was under way and not sent. The place in the list stays theirs. Other spellings of the address in capitals leave with it |
| E39 | Who left signs up again on that list | is back, in the old place, and gets the confirmation |
| E40 | The link is wrong, or the person or list is gone | "This link does not work", the same for all |
| E41 | An outside address no longer wants a form's emails (hosted) | a link in the foot; after a button the address counts as one that said no, and the step says so. Asking it again is up to the owner, once a day, as today |
| E42 | The Formward name | shown on hosted until it is switched off; not shown on an install until it is switched on, so that an update changes nothing a visitor sees |
| E43 | 10 steps, 50 fields | more are refused, and the page says so |
| E44 | A restore of an older copy | converted as in §2. Runs that wait in a copy are done after the restore only if they are younger than a day; older ones are failed, with "Try again" |

## 5. Risks

| Risk | How we know | Then |
|---|---|---|
| The conversion loses or doubles a setting of an existing install | the upgrade test of a real dsforms data file: each old setting is one step, one message brings the same email, notice and page as before | the task is not done |
| A message is told twice or never | the service is stopped between any two steps of a run, in all three ways in; afterwards every step ran once, or says why not | the phase does not end |
| Twenty behaves differently than its code reads | T33 runs a throwaway Twenty of today and the oldest one we support, with made-up people, and records its answers | what can't be done as drawn comes back to the owner before a page is built |
| The hosted service is used to send mail to strangers | one email for each address and form, counted against the plan; E31; one click ends it | the phase does not end |
| Freebies make copies slow | a backup of a file with 200 MB of freebies is measured | files move beside the database, with all that follows |

## 6. Decisions

| Decision | Choice | Who |
|---|---|---|
| Slack | the address is pasted, with the steps to get it | (owner, 2026-12-25) |
| Google Sheets | after launch | (owner, 2026-12-25) |
| Own domain | after launch, since it is complicated | (owner, 2026-12-25) |
| The first CRM | Twenty | (owner, 2026-12-21) |
| "Only messages with a tag" | comes with tags, in phase 5; not shown until then | (default) |
| A held message | gets no freebie; it goes out by email after "Not spam" | (default, told 2026-12-25) |
| Freebie emails | one for each address and form | (default, told 2026-12-25) |
| What a plan includes | switches in Stripe: Twenty, freebie, no Formward name. Everything else is in every plan | (default, told 2026-12-25) |
| Signing up again after leaving | back on the list | (default, told 2026-12-25) |
| Oldest Twenty | 1.17 (February 2026): the first with what we need | (default) |
| Where a key or address is kept | in the data file, as webhook addresses are today; never shown again, in no log, no export and no tool. Whoever has the file or a backup has them: the guide says so | (default) |

## 7. Still open

None.
