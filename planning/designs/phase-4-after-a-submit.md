# After a submit: technical design

Status: Approved (owner, 2026-12-25)
Phase: 4 · Boards: `design/batch-3/` (`form.actions`, `form.action`, `connect.twenty`, `form.fields`, `form.freebie`, `form.recipients`, `form.embed`, `public.form`, `public.thanks`, `email.freebie`), `design/batch-4/` (`settings.branding`), `design/batch-5/` (`waitlist.people`, `waitlist.write`, `public.unsubscribe`, `email.waitlist`), `design/batch-1/message` · Research: `research/phase-4-twenty.md`, `research/phase-4-unsubscribe.md`, `research/phase-4-sheets-and-slack.md` · Code map: auditor at fe5f21fc, 2026-12-25
Every choice below is the lead's proposal (default) unless marked with the owner's date.

## 1. What changes, in one paragraph

Today a form has three settings for what happens after a submit: one email address, one webhook and one page. The sends of a message that just arrived are not written down, so one that fails is lost. In their place a form gets a list of **steps**, and every message that is let in gets one **run** for each step, written in the same transaction that lets it in. One worker does the runs, tries again what failed, and writes what came of it; the open message shows that. Email, Slack, Discord, webhook, Twenty, waitlist and the freebie's email are all kinds of a step, so each has history, tries and "Try again" without code of its own. Beside it: which fields a form accepts, a ready-made form for any site, the freebie, a link to leave a waitlist, and a switch for the Formward name.

## 2. Data model

All in a data file: an install's one, and each organization's own. The main database gets three columns of `plans` and of `exceptions`; `notice_addresses` gets a random key and when somebody said no; and an organization is noted as having a try due, and when, as it is for mail today, so that one that nobody opens is not forgotten.

| Table | Holds |
|---|---|
| `steps` | id, form, place in the list, kind (`email`, `twenty`, `slack`, `discord`, `waitlist`, `webhook`, `page`), on or off, target (the address, the page, the id of the waitlist), which field goes where (Twenty only) |
| `runs` | one for each message and step: kind and place as they were, state (`waits`, `done`, `failed`, `left_out`) with why in one word, tries, not again before, claimed until, what came of it in one short sentence, when. Goes with its message. Stays when its step is removed |
| `connections` | one for each kind (`twenty`): address, key, until when the key holds, since when, lost since when and why |
| `form_fields` | form, place, name, kind (`text`, `email`, `number`, `long`), required |
| `forms` (more columns) | `chosen_fields`, `trap` (default `_honeypot`), the ready-made form's title, button, thank-you text and colours, `steps_made` |
| `freebies` | one for each form: a link with a name for it, or a file's name and size; the email's subject and text; since when |
| `freebie_files` | the bytes of the file in pieces, apart: no list reads them, and a slow download holds neither the whole file in memory nor the database |
| `gifts` | who got a freebie: form, message, name, address, `person` (the address in the one spelling of its mailbox, by which one person counts once), a random key (128 bits), shown on the page or not, until when the key works. The email's own state is its run, of the kind `freebie`: written with the gift in the same write that lets the message in, not in the list of steps and not one of the ten |
| `gift_keys` | the keys in the emails of a gift, each with its own 30 days from the sending; "Send again" makes a new one, and the ones before go on working. They are in a backup, never in the file with everything |
| `waitlist_entries` (more columns) | `left_at`, `leave_key` (random, 128 bits, made with the first email to that person) |
| `left_people` | list and a hash of the address of somebody who left and was then removed by the owner, so that no step adds them again |
| `runs_taken_off` | a run and the id of a waitlist: the owner took off the person that this run's step had put there, so that a later try doesn't add them again. Goes with its run |
| `submissions.sent_key` | the random key of one filled-in ready-made form, so that a second try after a lost answer is not a second message |
| `settings` | name and value; the first is `show_name` |
| `plans`, `exceptions` (main database) | `twenty`, `freebie`, `own_name`: yes or no; an exception may say either for one organization |

**Existing data.** When a file is opened, each form with `steps_made = 0` gets its steps from its three old settings in one transaction: email, then Slack, Discord or webhook, then page. `steps_made` becomes 1. From then on only the conversion reads the old columns; whoever saves steps still writes the first active one of each kind into them, because `docs/upgrading.md` promises that the older version opens the same data and finds its forms working. What was changed while going back is not taken over; the guide says so. A copy from an older version has no such column, gets it with 0, and is converted the same way when it is restored. What an older version still owed (an email or a chat notice of a message that was let in) becomes a waiting run; on an install one of a message older than a day becomes a failed one with "Try again", so that the first start doesn't send old notices. Messages from before have no runs.

**Files are in the database**, up to 10 MB for each form, because backup, restore, "Export everything" and deleting an organization know only data files. The restore takes 100 MB today; it takes any size for which three times as much and 100 MB more are free (the three is measured in T41), says no before reading if not, and reads it to the disk, never into memory.

**Self-hosted and hosted** have the same tables. Only hosted has plan switches, counts emails, confirms outside addresses and keeps every call away from inner addresses.

## 3. Modules

| Package | What it adds or changes |
|---|---|
| `internal/store` | the tables above. `TakeSubmission`, `ReleaseHeld` and `ReleaseWaiting` write the runs in their own transaction. `DueRuns(now, after)`, `ClaimRun`, `RunDone`, `RunFailed`, `RunLeftOut`, `AgainRun`; a step is added, saved, moved and removed one at a time (`AddStep`, `SaveStep`, `MoveStep`, `RemoveStep`), so that an old tab brings nothing back. They replace the ways, claims and tries on `submissions`. The confirmation of a sign-up has no run and keeps its own round |
| `internal/steps` (new) | the one that does runs: `Runner.Message(id)` right after a message is let in, `Runner.Due(now)` for the rest. It asks a `Doer` for each kind: `Do(ctx, Run, Message) Outcome`; `Outcome` is done, try later (not before), failed for good, or left out, each with its sentence. Decides order, claims, waits and when to give up |
| `internal/reach` (new leaf) | `Guard`, `Guard.Judge(address)` for the moment of saving, and the transport, moved out of `webhook`, for every call to an address somebody typed |
| `internal/twenty` (new) | `Client`: `Check`, `Fields`, `Save(Person) (Outcome)`. Only it knows Twenty. On `reach`. Fields come through `/metadata`, which needs no right; the rest is REST, without `depth`. What it relies on was tried: `progress/phase-4/T33-source.md` |
| `internal/twenty/twentytest` (new, tests only) | a Twenty that runs in a test, made from what a real one answered in T33: its limits, both shapes of its field list, a key that ended, a person deleted there |
| `internal/webhook` | a `Doer` for `slack`, `discord` and `webhook`; a webhook gets the head `Formward-Run`, the same for every try of one run |
| `internal/mail` | a `Doer` for `email` and the freebie; heads for leaving a list (`letter.Letter.Leave`), one place writes them |
| `internal/fields` (new leaf) | `Rules.Judge(posted) (kept, []Problem)`: what a form accepts, pure |
| `internal/handler` | the sections After a submit, Fields, Freebie and Ready-made form; Twenty; Branding; the public addresses below. `Telling` and `ways` go |
| `internal/plan`, `internal/pay`, `internal/service` | the three switches, read from Stripe's settings of a product; one that is missing means no and is named by `plan check`, so that the products made before the update stay right; `InForce.Has(plan.Twenty)` is the one question |
| `internal/hosted` | the nightly round and the round every 45 seconds call `Runner.Due` in place of what they do now; the page that ends emails to an outside address |
| `internal/takeout` | steps (an address or key only as "set"), runs, fields, freebies with the file, who got one, who left |

**Addresses.** Public, found by the form's or waitlist's id as today, so that hosted knows the organization: `GET /f/{form}/form` (the ready-made form), `GET /f/{form}/thanks`, our thank-you page, which knows its form and so whose name stands on it (`/success` stays for old links, without a name), `/f/{form}/thanks/{key}` with the freebie and `/f/{form}/thanks/{key}/file`, `GET` and `POST /w/{waitlist}/leave/{key}`, `GET /embed.js`; on hosted `GET` and `POST /notices/stop/{key}`. What a visitor sends stays behind the rate limit of today. Looking at a form has a wider one of its own, `embed.js` has none and is kept by browsers for an hour at most, and of the links to leave a list only those that nobody has are counted, because a mail provider leaves for many people from few addresses. In a frame of another site may stand what may today, pages for visitors, and the new ones of them; nothing else. In the admin: `/admin/forms/{form}/after…`, `/fields`, `/freebie`, `/ready`, `/admin/twenty`, `/admin/settings/branding`; `roles.Forms` for all of them (owner and admin), `roles.Name` for branding, and `roles.Mark` for "Try again".

**The ready-made form** is a page of ours in a frame that `embed.js` puts in. The visitor's browser sends from our page to our own address, so no other site gets any right to read our answers. The frame tells the script its height and, when a page of the owner's own is to follow, that address; the script listens to our origin alone and goes only to `http` and `https`.

**Agents:** no tool can change a form today, and none is added: that is F58, phase 5. `get_submission` also says what each step did, without addresses or keys.

**Rules of `AGENTS.md` that change (decision record 0008):** the packages `steps`, `reach`, `twenty` and `fields`, and what they import; "whatever a path withholds, the path that reverses it delivers" is held by the runs from now on. No new library.

## 4. Behaviour at the edges

| | Case | What happens |
|---|---|---|
| E1 | A message is let in: on arrival, by "Not spam", or when a waiting one is freed | its runs are written in the same transaction, from the steps that are on at that moment. No way in can forget one |
| E2 | A message is held, waits over the limit, or was trapped | no runs yet, or none. The page step answers every visitor alike and has no run, so such a message lands on the same page as an accepted one. Only a freebie is missing on ours, without a word about why: with a freebie, and only then, a held message can be told from an accepted one (decision record 0008) |
| E3 | The order | from top to bottom: the next one begins when the last has ended, or 10 seconds after it began, so that a mail server that hangs holds up nobody. A step that failed or has to wait does not hold up the next. Several messages go at once. The visitor never waits for a run |
| E4 | A step fails | tried again after 1 minute, 10 minutes, 1 hour and 6 hours, then `failed` with "Try again". An answer that no try will change (an address that is gone, a key that is refused) fails at once An email has 8 minutes for one try, as a slow mail server may take them; a webhook and a notice keep theirs (lead, 2026-12-28) |
| E5 | The service stops in the middle of a run | the claim ends after 10 minutes and the run is taken up again; the claim counts as a try, so a step that brings the service down ends after five. Between handing something over and writing it down it can go out twice, as today, but is never lost |
| E6 | One run done twice (its answer was lost) | Twenty: found by our own ids, nothing is doubled. Webhook: the same `Formward-Run`. Slack and Discord: may show a message twice; they have nothing against it |
| E7 | Two at once: a "Try again" while the worker is at it, or two clicks | one claim, one try |
| E8 | A step is changed, switched off or removed while a run waits | changed: the run uses what the step says now. Off or removed: the run is left out, and says so. What was done stays readable, also after its step is gone. A step keeps its id when it is saved |
| E9 | A step is added | it runs for messages that come after it, never for older ones |
| E10 | A message is marked as spam while runs wait, and restored later | waiting runs are left out because of the mark, and only those wait again after "Not spam". One that was in the inbox before and has no runs, from before the update, gets none: nobody is told a second time |
| E11 | A message or form is deleted | its runs, gifts and files go with it. A run that is under way ends, and writes nothing |
| E12 | The plan no longer has Twenty or the freebie, or email | the steps stay and say "Not in your plan". Their runs are left out for good, as emails are (PAY-E15). Keys to a freebie that were given out work to their end. The Formward name shows again. Nothing is deleted |
| E13 | The plan can't be read | the run waits (PAY-E16) |
| E14 | An address inside our network, or one that leads there | refused on hosted when it is saved or tested, and again at every call, in whatever signs a number is written; so is a name without a dot or one that is only used inside (`.internal`, `.local` and their like), before it is looked up; an install may call what it likes. On hosted the number of an answer is shown only when the guard let the address through; for all else there is one sentence, as today |
| E15 | Twenty answers that the key ended, was withdrawn or is unknown | told by what the answer says, not by its number: the versions answer with different ones, and an older Twenty calls an ended key an unknown one. The connection counts as lost: its page, every form with that step and "What happened next" say so. Runs fail at once and use up no tries. After connecting again one button tries all that were missed |
| E16 | Twenty says that the key may not do something | failed, naming the missing right (today's Twenty answers 403, 1.17 answers 400, with the same code). The connection is not lost. The rights are See and Edit on people, companies and notes, and on today's Twenty on Note Targets too, which stand under "Advanced objects"; there is no right to create |
| E17 | Twenty asks to slow down, or the turn has not come | not again before the time it names; one run at a time for each connection, and at most 60 calls a minute. Waiting for that is no try and holds up no other step. A run that Twenty itself puts off for a whole day without a break fails; a time in which the service was off, or the turn had not come, ends such a row. A run that asked Twenty something and ran out of its time has had a try |
| E18 | The person is in Twenty already | found by address, in small letters. Only empty fields are filled; what a colleague wrote stays. If Twenty says "exists already" although nobody is found by the address: is there a deleted contact with this message's own id, then a colleague deleted what the first try made, and it is left so; is there a deleted one with the address, then it is put back by its address alone (E20), and only then filled. Each message adds one note |
| E19 | The message has no address that can be read | a new contact, with an id made from the message, so that a second try finds it |
| E20 | The person was deleted in Twenty | today's Twenty makes a new one. An older one refuses that, and only then the old contact is put back, by a request with nothing but the address: on today's Twenty the same request would make an empty contact, so it is sent only where a deleted one with that address was found and a new one was refused |
| E21 | A name in one field | the first word is the first name, the rest the last name. One word is the first name |
| E22 | A company | an existing one of the same name, whatever the capitals, the oldest if there are several; else a new one. We ask with a pattern in which every special sign stands for any sign, and compare the names ourselves: quoting fails for some names, and a "%" would find somebody else's. Only for a person who has none; one whose company was deleted in Twenty has none, as Twenty itself shows it. Nothing is linked to a deleted company |
| E23 | What the visitor wrote goes into a note | exactly as typed, a paragraph for each line, in the form in which Twenty keeps its own text (`blocknote`): both versions show it with no links or headings. Only the zero character is taken out, which Twenty can't store |
| E24 | A waitlist step | the person joins with the message's address and name, and gets that list's confirmation; both are one run, so a stop in between loses neither. On it already: done, "already on the list". No address: left out. Left the list earlier: left out; only the person can come back. The list was deleted: the step stays and says so, its runs are left out. A step does what it says now (E8), so somebody whose list was changed between two tries is on both |
| E25 | Does a person added by a step count towards the plan | no: the message counted already |
| E26 | A form accepts only chosen fields | the order is: fields, trap, rules and spam check, limits. So a refusal is the same with and without the trap filled in, and tells a bot nothing. Other fields are dropped; a missing required one or a value of the wrong kind is refused with 422, naming each field; nothing is stored, held or counted |
| E27 | What a field's kind means | Email: `sender.ReadAddress` and the check of today, one answer for both: always the 422, never one that names no field. Number: digits with a sign, and a comma or point; kept as typed. Text: one line. Empty and only blanks count as missing |
| E28 | The trap field was renamed | only the new name traps. `_honeypot` stays a name that is never kept as a field |
| E29 | A freebie for a message that was let in later | by email only; whoever sends the same form again with its key (a double click, a reload) is shown it on the page too |
| E30 | The same address asks again | the page shows the freebie again; no second email while the first one waits or was sent and its key works. Capitals and what follows a "+" make no difference. On hosted the freebie shares the 3 emails a day for one address with the confirmations. "Send again" stands beside an email that failed or was left out |
| E31 | What a visitor typed goes into an email to them | the name only, and only up to 60 signs with at most four digits, without a line break, a slash or anything that reads as an address; else the greeting goes without it. Same rule for the waitlists' emails |
| E32 | A form with a page of the owner's own | visitors land there and get the freebie by email. Without email too, nobody gets it: the section says so |
| E33 | A freebie's key | works for 30 days; then the page asks to fill in the form again. Replaced meanwhile: it gives the new one. Removed: "This is no longer given". "Send again" makes a new key |
| E34 | The file | 10 MB are 10 × 1024 × 1024 bytes; the whole file is stored or nothing. Always a download, never shown in the browser. Programs and scripts are refused, by their ending and their first bytes; the page says to give a link instead |
| E35 | A ready-made form of a form that is not there | "This form is closed" |
| E36 | The site forbids frames or scripts of others | the form can't show; the guide says what to allow. "Open it" gives a page of its own to link to |
| E37 | A person leaves a waitlist | by the button on our page, or by the button of their mail program (RFC 8058): that one answers 200, without a question, a cookie or a redirect. Opening the link alone changes nothing |
| E38 | Who left | gets nothing more from that list, not even what was under way and not sent. The place in the list stays theirs. Other spellings of the address in capitals leave with it |
| E39 | Who left signs up again on that list | is back, in the old place, and gets the confirmation: once for each leaving, and 3 a day at most for one address, so that a stranger who signs somebody up again and again can't flood them. Of two spellings only the older comes back. It takes nothing of the plan |
| E40 | The link is wrong, or the person or list is gone | "This link does not work", the same for all |
| E41 | An outside address no longer wants a form's emails (hosted) | a link in the foot; the page says that it ends the emails of all forms of this organization, and a button does it. The step says so. Saving the form doesn't ask it again, only the owner's button does, once in 24 hours, and after three times without a yes no more (owner, 2026-12-31) |
| E42 | The Formward name | shown on hosted until it is switched off; not shown on an install until it is switched on, so that an update changes nothing a visitor sees |
| E43 | 10 steps, 50 fields | more are refused, and the page says so |
| E44 | A restore of an older copy | converted as in §2. Whatever waits in a copy becomes failed, with "Try again": nothing is sent by a restore, as `docs/hosted.md` says today |
| E45 | Names of fields | read without blanks around them and without a difference between capitals, kept as the owner spells them. One name sent twice: the first counts, as today. Two spellings of one: refused |
| E46 | The rules of a form can't be read | "Busy right now", and nothing is taken; never as if any field were accepted |
| E47 | Rules are changed after messages came | what is there stays as it came, also when it is let in later |
| E48 | A trap named like a field people fill in, one of the chosen ones, or `name`, `email`, `message` | refused: every real message would be thrown away unseen |
| E49 | A required field that the owner's own form does not have | every message is refused. The log says so, and after saving the page warns when the last message did not have it |
| E50 | A ready-made form after a lost answer, or two quick clicks | one message: each filled-in form has a random key |
| E51 | "Too many tries", "busy" and "too long" in a ready-made form; our data can't be read | each has a sentence of its own; "can't be shown right now", never "closed" |
| E52 | The line for a ready-made form stands twice, is loaded late, or in the head of the page | a frame for each line; late works; in the head nothing shows and the browser's console says why |
| E53 | Leaving while an email is on its way | leaving removes that person's waiting emails in the same write. A confirmation asks right before it goes |
| E54 | An older copy is put back | who left since, and the keys in emails, are carried over from the present data. An empty install can't know them; the guide says so |
| E55 | The owner removes somebody who left | they are gone from the list, and no step adds them again; only the person can |
| E56 | An install without https | the link in the foot, but not the two heads for mail programs, which must lead to https |
| E57 | Counts of a waitlist | "signups" includes who left, "Send to" doesn't. The CSV says when somebody left |
| E58 | An organization that nobody opens has a try due | it is noted before the message is stored. If it can't be, the message is taken all the same and the nightly round finds it |
| E59 | "Try again" | one try, not a new series |
| E60 | An install without a mail server | email runs are left out and say so, instead of failing five times |
| E61 | An answer that is not Twenty's: a page of a proxy, a redirect | tried again later, never "lost", and the key is sent to no other address |
| E62 | Twenty is disconnected, or the new key is of another workspace | runs wait for nothing: they fail and can be tried again. People and notes are looked for anew there. A late no to the old key does not end the new connection |
| E63 | A field was removed or switched off in Twenty, or Twenty refuses a value | removed or switched off, read from Twenty's list of fields, since it takes a write to one that is off: fails at once and names it. Refused: the value goes into the note, and the rest is saved. An older Twenty takes any text for an address and cuts a phone number without a word, so both are judged here before they are sent |
| E64 | "Send a test" | an email, Slack, Discord and a webhook send a made-up message to what is typed, saved or not. Twenty is asked whether the key works, and nothing is written. A waitlist and a page have no test |
| E65 | When a step counts as failing | when its newest run that ended has failed. The notice says how many since the last one that worked, without those still being tried |
| E66 | One Twenty step and one page for each form | a second one is refused. Any number of the other kinds, ten in all |
| E67 | "In your form" on Twenty's page | the chosen fields; without them name, email, company, message and the names in the last 50 messages |
| E68 | Basics shows "Send an email to" | it is the first email step, shown there too: saved in one place, seen in both. Empty removes that step |
| E69 | What the page says about the email | "We also send it to …" while the email waits or was sent; nothing about it when there is none |
| E70 | A freebie in a ready-made form, and for a script that sends by itself | under the thank-you text; and every JSON answer of a form with a freebie names a page of thanks, alike for all. For a message that was held or trapped that page is the plain one |
| E71 | What an email to a visitor says about where it comes from | the form's name, as in the inbox. On an install that is also the name at the top; on hosted the organization's |
| E72 | An older version meets the new switches in Stripe | it refuses settings it doesn't know. The guide says: update first, then set them |
| E73 | Where "Made with Formward" leads | to our public site, the same for everybody |

## 5. Risks

| Risk | How we know | Then |
|---|---|---|
| The conversion loses or doubles a setting of an existing install | the upgrade test of a real dsforms data file: each old setting is one step, one message brings the same email, notice and page as before | the task is not done |
| A message is told twice or never | the service is stopped between any two steps of a run, in all three ways in; afterwards every step ran, none is forgotten, and only what stopped between handing over and writing down ran twice (E5) | the phase does not end |
| Twenty behaves differently than its code reads | T33 runs a throwaway Twenty of today and the oldest one we support, with made-up people, and records its answers | what can't be done as drawn comes back to the owner before a page is built |
| The hosted service is used to send mail to strangers | one email for each address and form, 3 a day for one address in all of the service, counted against the plan; E31; an exception takes the freebie from one organization | the phase does not end |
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
| A stranger signs up somebody who left | they are back, as with every sign-up form without a confirmation; E39 keeps it from being used to flood. A question by email first would be safer, and is one more email for everybody | (default) |
| Oldest Twenty | 1.17 (February 2026): the first with what we need | (default) |
| Where a key or address is kept | in the data file, as webhook addresses are today; a key is never shown again; an address is shown to whoever may change it, as today. Neither is in a log, an export or a tool. Whoever has the file or a backup has them: the guide says so | (default) |

## 7. Still open

None.
