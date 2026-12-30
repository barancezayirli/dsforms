# Phase 4 — After a submit
Status: Done (2026-12-29), approved by the owner 2026-12-25
Spec: specs/after-a-submit.md · Design: designs/phase-4-after-a-submit.md · Handoff: the pictures in design/batch-1 (message), batch-3, batch-4 (branding) and batch-5
Done when: a message sent through a ready-made form on another site lands in the inbox, in a Twenty contact, in Slack and on a waitlist; the visitor has the freebie on the page and by email; the message shows all of it, one step that failed is tried again; and somebody leaves the waitlist with one click. On an install and on hosted.

## Background
First the list of steps and its runs, because everything else is a kind of step. Beside it what does not need them: Twenty tried for real, the fields, leaving a list, the plan's switches. Then the pages, then what builds on two of them. Existing installs keep doing exactly what they do.

It starts beside the end of phase 3 (owner, 2026-12-28), from feature/phase-3, which is merged in again whenever it moves: both change the forms' settings, the plan page and the rounds of the hosted service. Phase 3 is finished and merged first.

## Waves
- W1: T32 ∥ T33 ∥ T38 ∥ T40 ∥ T43      (T32 owns the messages' tables and everything that sends a message; T33 internal/twenty and internal/reach; T38 the forms' columns, submit_fields and the sections of the settings; T40 the waitlists, their confirmations and the heads of an email; T43 internal/plan, pay and service)
- W2: T34 ∥ T35 ∥ T39 ∥ T41      (T34 owns After a submit; T35 the open message and get_submission; T39 the ready-made form; T41 the freebie and the thank-you page, after T39)
- W3: T36 ∥ T37 ∥ T42 ∥ T45      (T36 owns Twenty's pages; T37 the waitlist's own step; T42 the freebie's email and who got it; T45 hosted's outside addresses)
- W4: T44
- W5: T46

### T32 · Steps: every one is written down and tried again
Status: done
Covers: ACT-R1, ACT-R2, ACT-R4, ACT-R7, ACT-AC5, ACT-AC6, ACT-AC7, ACT-AC8, ACT-AC12, ACT-AC14
Depends on: none
Touches: internal/store, internal/steps (new), internal/handler (submit, owed, quarantine, limits), internal/hosted (background), internal/service, internal/webhook, internal/mail, main.go, routes.go, internal/takeout, AGENTS.md §3
Builder: adapter-builder · strict review

#### Why
A notice that fails for a message that just arrived is lost today, and each new kind of step would need its own way of trying again. The pages stay as they are in this task: the three old settings are steps underneath. Design: §1, §2, E1 to E13, E44, E58 to E60.

#### Rules
- One list says which kinds there are; a kind without somebody to do it fails a test.
- Phase 1's to 3's tests about notices, held and freed messages hold unchanged, with two exceptions, each judged by name: those that count three tries, now five; and those that set the old columns by SQL, which must set steps or runs, or "nothing was sent" passes for nothing.

#### Interfaces
Consumes: nothing
Produces: tables `steps`, `runs`; `store.Step`, `store.Run`, `store.Steps(form)`, `AddStep`, `SaveStep`, `MoveStep`, `RemoveStep`, `store.DueRuns(now, after)`, `ClaimRun`, `RunDone`, `RunFailed`, `RunLeftOut`, `AgainRun`; `steps.Runner{Do map[string]Doer}` with `Message(id)` and `Due(now)`; `steps.Doer`, `steps.Outcome`

#### Cases
- ACT-R1: a form with an email, Slack, a webhook and a step that is off; a message arrives, is given back by "Not spam", or is freed → each step that is on at that moment has one run, written together with the message; when a run can't be written nothing is stored and the visitor is not told that it worked (design E1)
- ACT-R1: a message is held, trapped, or waits over the limit; a form has no step, or a page alone → no run. The visitor gets the same answer as for an accepted one, the owner's own page too, so nobody learns that it was held (design E2; default)
- ACT-AC5: the first step never answers → the visitor has the answer before any step begins; the next step begins when the first has ended or has taken 10 seconds, in the order of the list; the first counts as one failed try when its own time is up (default)
- ACT-R2: 200 runs of one form are due for an address that never answers, and one of another form → the other form's is tried without waiting for the 200 (default)
- ACT-AC6: steps are added, changed and switched off while a message is held; then "Not spam" is pressed twice at once, alone and among ticked ones → each step that is on now runs once, by what it says now (design E1, E7)
- ACT-AC6: a message with one step done, one waiting, one failed and one left out for its plan is marked as spam and restored, five times over, with a step added in between → the waiting one goes out once, after a restore, and its tries go on counting; the other three and the added step do nothing (design E9, E10; default)
- ACT-AC6: a message is marked as spam, or deleted, while a step is under way → that step ends and is noted as done if it worked; if it failed it is left out because of the mark; of a deleted one nothing is written and nothing is an error. Restored while still under way → it is sent once (design E7, E10, E11)
- ACT-AC7: "Not spam" in a full month → the message waits and has no run; freed three weeks later, by the night and by a change of the plan at the same moment, in an organization that nobody opens → each step that is on then runs once, and a freed sign-up still gets its one confirmation (design E1, E7; default)
- ACT-AC8: forms from before with an email alone, each kind of chat address, a kind that is no known one, a page such as "/thanks", an address typed oddly, all three, and nothing → the same as steps in the order email, chat or webhook, page. One message brings the same email, notice and page as before; the forms' pages, an agent and the file of an export say the same as before (AC8, design §2)
- ACT-AC8: the update is cut off between any two forms, is begun by two programs at once, or is followed by a second start → each old setting is one step, none is missing or there twice (design §2)
- ACT-AC8: messages from before: one that was told of is marked as spam and restored → nothing goes out; one the filter held is restored → each step once; one in the inbox whose notice had failed → not sent by the start, but failed with "Try again" when it is more than a day old, else it waits as any other (GRD-R3, design §2)
- ACT-R4: after the update somebody goes back to the version before, as the upgrade guide says → its forms still have their address, webhook and page, as they were last set. Nothing of this version but the update itself reads them there, and code that does fails a test (GRD-R9; default)
- ACT-R4: while a run waits the form's settings are saved unchanged, with a new address, with Slack made Discord, with the address cleared, or its person leaves the organization → it goes out as before; to the new address; in Discord's form; the last two are left out and say so (design E8; default)
- ACT-R4: a copy from before, and one of this version with runs that wait, are under way or failed, are put back, on an install and for one organization → steps as above; nothing that waited in the copy goes out by itself, it is failed with "Try again". What was held is told of when it is given back (docs/hosted.md; default)
- ACT-AC12: the other side is away for ten minutes; for eight hours; answers what no try will change → done at the third try, 11 minutes on; failed after the fifth, 7 hours and 11 minutes on; failed at the first. A clock that was wrong for a while puts no try off by more than 7 hours, a little over the longest gap, so that a clock set back by a moment uses up no try (design E4; the clock is a default, the hour from the review, lead, 2026-12-28)
- ACT-AC12: the same in a hosted organization that nobody opens and whose data is closed by then → each try is made within a minute of its time; where that could not be noted, the next night makes it (default)
- ACT-AC14: the service is killed before the message is stored, before a step is begun, while it is under way, after it was handed over and before that is noted, and between two steps, for each way in → never lost: what was under way is taken up 10 minutes later, and what was handed over and not noted may go out twice, a webhook with the same number. Stopped in order → what was cut off is done right after the start and counts as no try. A step that brings the service down each time is failed after five (design E5, E6; default)
- ACT-R7: the plan can't be read → the run waits and no try is counted. The plan has no emails, they are used up, the address has not said yes, or an install has no mail server → left out for good with its reason, chat and webhook go out, and nothing is sent later when there is room again (design E12, E13, PAY-E15, PAY-E16; the mail server is a default)

#### Criteria
- [x] ACT-AC5
- [x] ACT-AC6
- [x] ACT-AC7
- [x] ACT-AC8
- [x] ACT-AC12
- [x] ACT-AC14

### T33 · Twenty: every call we need, tried and recorded
Status: done
Covers: ACT-R8, ACT-AC17, ACT-AC18, ACT-AC49
Depends on: none
Touches: internal/reach (new), internal/webhook, internal/twenty (new), internal/twenty/twentytest (new), internal/hosted, AGENTS.md §3
Builder: adapter-builder · strict review
Sources: research/phase-4-twenty.md, progress/phase-4/T33-source.md (2026-12-28: what both versions answered; where they differ, this one holds)

#### Why
What we know of Twenty is read from its code. Before a page is built on it, each call is made against a throwaway Twenty on this computer with made-up people, today's version and the oldest we support, and what it answered becomes the one our tests run against. Design: §3, E14 to E23, E61 to E63.

#### Rules
- Never the owner's own Twenty. The throwaway one is removed afterwards.
- The guard is moved, not copied: `webhook` uses it from its new place, and its tests move with it.

#### Interfaces
Consumes: nothing
Produces: `reach.Guard`, `Guard.Judge(address) error`, `reach.Client(Guard)`; `twenty.Client` with `Check(ctx) (Rights, error)`, `Fields(ctx) ([]Field, error)`, `Save(ctx, Person) (Saved, error)`; `twenty.ErrLost`, `ErrMayNot`, `SlowDown{Until}`; `twentytest.New(t)`

#### Cases
- ACT-R8: every call below, made to today's Twenty and to 1.17 with made-up people → what each answered is written down, and the Twenty of our tests answers just that; what neither does as described comes back before a page is built (design §5)
- ACT-R8: two messages of one new person at the same moment, or a colleague adds the person between our look and our save → one contact and a note for each message; "exists already" makes us look again, and nothing that stands there is written over (design E18; default for the second look)
- ACT-R8: somebody who was deleted in Twenty writes again → today's Twenty makes a new contact, and never an empty one beside it; 1.17 refuses a second one, so the old one is put back by the address alone, with its name as it was, and then only its empty fields are filled. A contact that our first try made and a colleague deleted before the second stays deleted, and the run is done (design E18, E20; default, tried)
- ACT-R8: no address, or one that can't be read → a contact with an id made from the message, the same one at a second try; the unreadable text stands in the note. Neither a name nor an address → left out, "Nobody to save" (design E19, D12; default for the last two)
- ACT-R8: Twenty refuses one value that a visitor typed, or two, such as "call me" as a phone → the person is saved without them, they stand in the note with their fields' names, and the run says so. 1.17 takes "call me" as an address and cuts "+31612345678 or call" to the number: neither is sent as such (default; shared with T36; tried)
- ACT-AC18: today's Twenty and 1.17 answer the same thing in different ways: a missing right with 403 or 400, an ended key with "Token has expired." or "Token invalid.", a record that is gone with 400 or 500, too fast with or without a time → the same outcome here (lead, 2026-12-28; tried)
- ACT-AC18: a second link of one note to one person, which 1.17 allows → the link has an id of its own from the message, so there is one after any number of tries (tried)
- ACT-AC17: a colleague left "Ada" as first name and no last name, and the form says "Grace Hopper" → the name stays "Ada"; a name is filled only when both parts are empty. A value of blanks counts as empty, on both sides (D11, default)
- ACT-AC17: the address is only the second address of somebody in Twenty → a contact of its own, as Twenty itself does it (default)
- ACT-AC17: a company typed as "%", "_", "Acme, Inc", "Acme)" or with a quotation mark → only a company of exactly that name is linked, capitals and blanks at the ends aside, the oldest of several; "%" never links somebody else's company (design E22; default for the exact name)
- ACT-AC17: the person has a company in Twenty, and the form names another → theirs stays, and the other is neither looked for nor made. Theirs was deleted in Twenty → they have none, and the form's is linked (design E22; lead, 2026-12-28)
- ACT-AC18: the answer is lost, or the service stops, right after the contact, the company, the company's link, the note, and the note's link; each on both versions → after the next try there is one of each, and all are linked (AC18, design E6)
- ACT-AC18: a colleague deleted or changed the note, or the company, between two tries → it is not brought back or changed, and the run is done (default)
- ACT-AC18: a text with links, headings, lists, blank lines, HTML, a zero character and signs that turn the direction, as long as a form takes → the note keeps it exactly as typed on both versions, without the zero character alone, which Twenty can't store, so that no message fails for ever (design E23; tried)
- ACT-AC18: Twenty says the key ended, is unknown or was withdrawn; that it lacks a right; that we are too fast, with a time, without one, or with a senseless one → lost; failed with the right's name; not before that time, by our own waits, or after an hour at most. Too fast uses up no try (design E15, E16, E17; default for the hour and the tries)
- ACT-AC18: what answers is not Twenty: a proxy's page with 401, 403 or 502, a redirect, an endless or unreadable answer, or none within 10 seconds → "Twenty did not answer", tried later; never lost and never saved. The key goes to no other address, and stands in no error and no log (default)
- ACT-AC49: a webhook, Slack, Discord or Twenty address inside our network: as a number in any way of writing, of the old or new kind, as a name, or behind a redirect → on hosted refused when it is saved and at every call; an install calls it (design E14)
- ACT-AC49: a name that led outside when it was saved leads inside when it is called, or to both; a name that nothing is found for when it is saved → nothing is connected, and the run fails at once with a sentence that doesn't say what is there; the last is saved, and judged at each call. A call added later that passes the guard by fails a test (design E14, ORG-R17; default for the unknown name and the test)

#### Criteria
- [x] ACT-AC17
- [x] ACT-AC18
- [x] ACT-AC49

### T34 · After a submit: choose the steps
Status: done
Covers: ACT-R3, ACT-R5, ACT-AC1, ACT-AC2, ACT-AC3, ACT-AC4, ACT-AC9, ACT-AC10
Depends on: T32, T33, T38
Touches: internal/handler (forms, steps), templates, static/app.js, static/app.css, internal/roles, routes.go, e2e
Builder: screen-builder · strict review
Handoff: form.actions.none, several, off, failing; form.action.pick, email, webhook, discord, page, errors, worked, failed; form.settings.basics; form.connect.nopage

#### Why
An owner can only fill in one address, one webhook and one page. Here they see and build the list. Slack's page has Discord's shape, with the steps to get the address. Twenty and the waitlist are offered from their own tasks on. Design: §3, E8, E9, E43, E64 to E68.

#### Interfaces
Consumes: `store.Steps`, `AddStep`, `SaveStep`, `MoveStep`, `RemoveStep`, `steps.Doer` (T32); `Guard.Judge` (T33); `handler.FormSection`, `sorted-rows` (T38)
Produces: the parts `step`, `step-kind` and `connection` in templates/parts.html; `handler.StepPage(kind)`, the one list of kinds with their page

#### Cases
- ACT-R3: JavaScript is off, or somebody uses the keyboard alone → adding, saving, testing, switching, removing and moving all work; each step has "Move up" and "Move down", and with JavaScript it can be dragged too (default: no control for the order is drawn)
- ACT-R3: a step is removed here while another tab still shows it, and is then saved, moved, switched or tested there → "This action is no longer there", and nothing comes back. Removing asks first, without JavaScript too (default)
- ACT-R3: a test is pressed while what was typed isn't saved → what stands in the fields is tried, nothing is saved, it all stays, and the page says it isn't saved yet; with a mistake in it nothing is sent (default)
- ACT-R3: which kinds have a test → email, Slack, Discord, webhook; Twenty's looks whether the key and the fields still hold and saves nobody; a waitlist has none; a page has "See our page" (default)
- ACT-R3: a test email on hosted → goes only to an address that said yes, counts as an email of the plan, and is one of the 10 tests an organization has in a minute, whatever the kind (ORG design E16 and E17, PAY-R17; default)
- ACT-AC1: a step is "failing" → when its newest run that ended has failed; the notice counts those that failed since the last that worked, and not those still being tried. One that works takes it away (default)
- ACT-AC1: Slack, Discord and a webhook in the list → the server's name and the last four signs of the address, so that two of them can be told apart; no channel, since we don't know it (default; the drawing names a channel)
- ACT-AC2: a form that has a Twenty step or a page already; one with ten steps; two tabs that add the tenth at the same moment → that kind says "Already in the list"; no kind is offered, and the page says why; one is added, the other refused with everything typed still there (design E43; design E66)
- ACT-AC3: an address that is empty, without https://, with another scheme, without a server, or inside our network on hosted; two email addresses in one field → its own error at the field, nothing saved, everything typed is there. Blanks at the ends are cut off. A Slack-like address of another service is taken (drawn words; default for the last)
- ACT-AC3: the test is answered with success, with a redirect, with 404, too late, or not at all → an install names each, and how long success took; hosted names the number of an answer, and for all else says that the address could not be reached (ORG-R17, design E14)
- ACT-AC3: "Our thank-you page", a path, a page of another site; that step is switched off or removed → visitors land there; then on our page again, and a form's own choice of a page on that site no longer counts (default)
- ACT-AC4: the list is put in another order in two tabs, one of them out of date → each press moves one step within the list as it is now; steps added or removed elsewhere stay so. Two who save one step: the later holds, for that step alone (default)
- ACT-AC9: a step is switched off while a run of it waits, then on again → that run is left out for good, the next message brings none while it is off, and brings one after it (design E8, E9)
- ACT-R5: a member opens the list or a step by its address, or sends a save, a test or a move → "Nothing was changed", with no address on the page or in its source. An owner and an admin read whole addresses, but never Twenty's key (ORG §5a; default)
- ACT-R5: the id of a step of another form, or of another organization → "not there", and nothing of it is told or changed (default)
- ACT-AC10: steps of every kind, some failed; a member's pages, an agent's answers, the exported file, notices, sentences of runs, the log → no address of a webhook, Slack or Discord and no key; the file says "set". An agent still learns that a chat is set, and that of an admin the first email address, as today (AC10; default for the first of several)
- ACT-AC1: the address in Basics is changed, emptied, or typed where there was none → the first email step is changed, removed, or made as the first of the list; both pages show the same (design E68)

#### Criteria
- [x] ACT-AC1
- [x] ACT-AC2
- [x] ACT-AC3
- [x] ACT-AC4
- [x] ACT-AC9
- [x] ACT-AC10

### T35 · What happened next, on each message
Status: done
Covers: ACT-R6, ACT-AC11, ACT-AC13
Depends on: T32
Touches: internal/handler (submissions), templates (the open message), internal/mcpserver, e2e
Builder: screen-builder · strict review
Handoff: batch-1 message

#### Why
Whether a notice went out is nowhere to be seen today. Design: §1, E4 to E8, E10, E59.

#### Interfaces
Consumes: `store.Run`, `AgainRun`, `steps.Runner.Message` (T32)
Produces: the part `runs` in templates/parts.html; `store.RunsOf(message)`

#### Cases
- ACT-AC11: a message with a step done, one failed, one that waits for its first try, one that waits for its third, and one left out → one line each in the order the list had, with what, when and why; the one that waits says when it is tried next, and only the failed one has "Try again" (design E4)
- ACT-AC11: QA: the open message as in batch-1 message, in light and dark, on a phone, by keyboard and without JavaScript; without tags, and without the name of a Slack channel, which nobody can know from a pasted address (D2, D25)
- ACT-AC11: a message from before the update, and one of a form without steps → the section is not there, and nothing says that something was or was not sent (design §2; default)
- ACT-AC11: a step was changed, moved, switched off or removed since → the line keeps the kind, place, time and result it had; where the step is off or gone it says so and has no button (design E8)
- ACT-AC11: what happened can't be read → the message is shown, and the section says that it could not be read, not that nothing happened (default)
- ACT-AC11: a message was marked as spam and restored → what was done is still there with its old time; what was left out because of the mark waits again (design E10)
- ACT-R6: the mail server's refusal repeats the address, or the other side answers with markup, an address or a key → the line has a sentence of our own; none of it is on the page, in an agent's answer or, on hosted, in the log (ACT-R5)
- ACT-R6: a webhook fails on hosted, and the same on an install → hosted says only that it could not be delivered, and an install also why, so that nobody can look around our network (design E14, as today)
- ACT-R6: an agent reads the message; one of a form its token does not have; one that waits over the limit; and one whose runs can't be read → kind, result, time and reason of each step, without an address; not found; not found; an error, not an empty list (design §3, ORG-E7)
- ACT-AC13: "Try again" on the second of three failed steps → that one is tried once, the other two stay failed. The page answers at once and says that it is being tried; when opened again it has the result (AC13; the answer is a default)
- ACT-AC13: the try after "Try again" fails too → failed with the new time and reason, and the button is there again; no four more tries follow by themselves (default)
- ACT-AC13: pressed twice at once, by two people, and from an old page after it was done → one try; the later ones read that it is being tried or was done, and nothing is sent again (design E7)
- ACT-AC13: from an old page, when the step was given a new address, was switched off or removed, or the message was marked as spam or deleted → the new address gets it; nothing is sent and the line says the step is off or gone; nothing is sent and the page says that the message is not in the inbox (design E8, E10, E11)
- ACT-AC13: the service is stopped, or killed, right after the press → that one try is made after the next start, and only that one (design E5)
- ACT-AC13: the plan can't be read, and the emails of the month are used up → it waits and is tried by itself; it is left out and says so (design E12, E13)
- ACT-AC13: somebody who may only read; somebody of another organization; a run of another message or form in the address; the address opened instead of pressed → sees the lines without a button and is refused; the last three find nothing. Nothing is sent by any of them (design §3, ORG-E1)

#### Criteria
- [x] ACT-AC11
- [x] ACT-AC13

### T36 · Save the person in Twenty
Status: done
Covers: ACT-R9, ACT-R10, ACT-AC2, ACT-AC3, ACT-AC15, ACT-AC16, ACT-AC19, ACT-AC20
Depends on: T33, T34, T43
Touches: internal/store (connections), internal/handler (twenty), internal/steps, templates, routes.go, internal/takeout, docs, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: connect.twenty.off, on, lost, fields; form.action.twenty

#### Why
Whoever works in Twenty copies people over by hand. Design: §2, §3, E12, E15 to E23, E61 to E67.

#### Interfaces
Consumes: `twenty.Client` (T33); `handler.StepPage`, `connection` (T34); `InForce.Has(plan.Twenty)` (T43)
Produces: table `connections`; `store.Connection`, `store.TryMissed(kind)`

#### Cases
- ACT-R8: two messages at once, of two people or of one, that name the same new company → one company: runs of one connection go one after the other, on hosted also between two organizations with the same Twenty as far as they share a connection (design E17; lead, from the review of T33)
- ACT-AC15: the address has blanks, a path or a slash at its end, no https://, or is that of Twenty's pages and not of its programs → blanks and path are cut off; without a scheme it is an error; where no Twenty answers the page says so and names https://api.twenty.com for Twenty's own cloud. http is taken on an install alone (default)
- ACT-AC15: the key has blanks around it, is wrong, or Twenty doesn't answer while connecting → blanks are cut off; else nothing is saved, an earlier connection stays, the address stays in its field and the key does not (default)
- ACT-AC15: a Twenty older than 1.17, or a key that may not read people, companies or notes → not connected, and the page names the version or the right. A missing right to write shows at the first message, by name (design E16, §6; default)
- ACT-AC15: where the key is made; how long it holds → "Settings, then Developers", and that older ones call it "APIs & Webhooks"; connected since, and until when the key holds, if the key says so. Only an answer of Twenty makes a connection lost, never that date (default)
- ACT-AC15: a plan without Twenty, one that can't be read, and an install → "Not in your plan", runs left out for good, connection and steps kept; runs wait; no word of a plan (design E12, E13)
- ACT-AC15: an owner, an admin, a member and an agent; the exported file; two admins who connect at the same moment → the first two connect and disconnect, a member is refused, nobody ever reads the key, the file says "set"; one connection, the later one, address and key together (R5; default)
- ACT-R9: which fields of the form can be chosen → the chosen ones where the form has them; else name, email, company and message, and those of its last 50 messages that were let in, never of held ones; what is mapped already stays
- ACT-R9: which places in Twenty are offered, and one chosen twice → Name, Email, Company, Note, Do not save, and the person's own text and phone fields; Name and Note join their fields in the order of the page, any other twice is an error (default)
- ACT-R9: a mapped field was removed in the form; one was removed in Twenty, or is missing in the workspace of a new key → the rest is saved; the step says which is gone, and its runs fail at once naming it, before anything is written, until another is chosen (default)
- ACT-AC16: a name of one word, of three, or none; no field for the note, or an empty one → design E21; a contact without a note. The note's title is the form's name (default)
- ACT-AC19: the key ends → from that answer on the page of Twenty, every form with that step and each such message say so; the runs after it fail without asking Twenty and use up no try. "Try again" on one message asks once, and success brings the connection back (design E15; default for the last)
- ACT-AC19: a refusal of the old key arrives after the new key was saved → the new connection holds, and that run is tried with the new key (default)
- ACT-AC19: after connecting again, the one button; pressed twice, or beside "Try again" on one message → it says how many, and tries every run of Twenty that has failed, whatever the reason, each once (design E7; default for "whatever the reason")
- ACT-AC19: the new key is of another workspace, and some messages were cut off in the middle in the first → what was missed is saved whole in the new one; what was done stays in the old one and is not done again (default)
- ACT-R10: Disconnect → asks first and names the forms; the key is deleted, the steps stay and say "Not connected", new runs fail like those of a lost connection, and the button brings them after connecting again (default)
- ACT-AC20: 100 messages in a minute, while another program uses up what the workspace may do, and the service starts anew in between → at most 60 calls a minute, all are saved once, waiting for a turn uses up no try, and the other steps of these messages don't wait for it (design E3, E17; default for the tries)
- ACT-AC2: "Save in Twenty" among the kinds, before and after Twenty is connected → leads to connecting first, then to what goes where; its page and errors match the design (default)
- ACT-AC3: each state and error of that page → as drawn, and nothing typed is lost (default)

#### Criteria
- [x] ACT-AC2, for Twenty
- [x] ACT-AC3, for Twenty
- [x] ACT-AC15
- [x] ACT-AC16
- [x] ACT-AC19
- [x] ACT-AC20

### T37 · Put the person on a waitlist
Status: done
Covers: ACT-R11, ACT-AC2, ACT-AC3, ACT-AC21, ACT-AC22
Depends on: T34, T40
Touches: internal/store (waitlists), internal/steps, internal/handler (steps), templates, e2e
Builder: adapter-builder · strict review
Handoff: form.action.waitlist

#### Why
Somebody who asks for a quote can go on a list without a second form. Design: E24, E25.

#### Interfaces
Consumes: `handler.StepPage` (T34); `store.Left`, `store.JoinedBy` (T40)
Produces: nothing

#### Cases
- ACT-AC21: a message with a name and an address, let in on arrival, after "Not spam", or once it was freed → at the end of the list with both, the confirmation has the right number, and the run says "Number 41 on the list". The list's own page changes nothing: the visitor lands where the form says (design E1, E24; default)
- ACT-AC21: the list has no confirmation → on the list, no email, and the run is done without a word of one (default)
- ACT-AC21: the service stops between joining and the confirmation, or the mail server refuses it → on the list once, and the same run tries the confirmation again; one that was handed over and never confirmed counts as sent (design E4, E5; default)
- ACT-AC21: on hosted no emails are left, or that address had its confirmations of the day → on the list, done, "without a confirmation", and none comes later (PAY design E15, ORG design E16)
- ACT-AC21: two messages of one person at the same moment, with other capitals; or the person signs up on the list itself just then → on it once, one number, one confirmation (default)
- ACT-AC21: the plan's month is full, but this message was let in → the person is on the list at once, doesn't wait, and the month's number stays as it is (design E25)
- ACT-AC22: on it already → number, name and what the list knows stay; no second confirmation; "Already on the list" (design E24)
- ACT-AC22: the person's own sign-up waits for room in the plan → their message puts them on the list at once, with a number and the confirmation, as it does with anybody (AC21); nothing waits any more (default, changed at the phase's end: before, they were told "Already on the list" and could be dropped with what waited)
- ACT-AC22: the person left, in other capitals too, or leaves just while the run is at it → left out, "Left the list"; nothing is sent, and "Try again" changes nothing (design E24, E38)
- ACT-AC22: somebody was removed from the list by an owner and writes again → at the end of the list anew, with a confirmation, as if they signed up (default)
- ACT-R11: no address, one that can't be read, or one that the list itself would refuse → left out, "No email address" (design E24; default for the last)
- ACT-R11: the waitlist is deleted while the step is there or a run is at it → the step stays and says "This waitlist is gone. Choose another"; its runs fail at once, and no other list is taken in its place. The question before deleting a list names the forms that use it (default)
- ACT-R11: there is no waitlist yet; or the id that is sent is of none, or of another organization's → the page says so and leads to making one; an error at the field, nothing saved (default)
- ACT-R11: two steps with two lists; two with the same list → on both, a confirmation of each; the second says "Already on the list" (D10; default)
- ACT-R11: after the step was done the message is deleted, or marked as spam and restored → the person stays on the list, and nothing is done twice (design E10, E11; default)
- ACT-AC2: "Add to a waitlist" among the kinds, with lists and with none yet → its page matches the design; with none it leads to making one (default)
- ACT-AC3: each state and error of that page → as drawn, and nothing typed is lost (default)

#### Criteria
- [x] ACT-AC2, for a waitlist
- [x] ACT-AC3, for a waitlist
- [x] ACT-AC21
- [x] ACT-AC22

### T38 · Choose which fields a form accepts
Status: done
Covers: ACT-R12, ACT-R13, ACT-AC23, ACT-AC24, ACT-AC25, ACT-AC26, ACT-AC52
Depends on: none
Touches: internal/fields (new), internal/store (forms), internal/handler (submit_fields, submit_refused, forms), templates, static/app.js, internal/takeout, e2e, AGENTS.md §3
Builder: logic-builder, screen-builder · strict review
Handoff: form.fields.any, list, errors; form.connect.html, copied; form.settings.basics, spam, saved, errors, delete

#### Why
A form keeps whatever is sent to it, and nobody can say that a field is needed (issue #30). The settings are one long page with one save; the drawn sections come here, because every later task adds one. Design: E26 to E28, E43, E45 to E49.

#### Rules
- The code to copy and the sentence beside it follow the chosen fields. The Formspree card comes after launch (F46).

#### Interfaces
Consumes: nothing
Produces: the sections of a form's settings, `handler.FormSection`, each with its own address and save; the part `sorted-rows`, a list that is put in order with a mouse, the keyboard or no script; `fields.Rules`, `fields.Field{Name, Kind, Required}`, `Rules.Judge`, `fields.Label(name)`; `store.FieldRules(form)`; the answer 422 with `{"error", "fields": {name: why}}`; `store.Form.Trap`

#### Cases
- ACT-R12: a form from before the update, or from an older copy that is restored → accepts any field, its trap is `_honeypot`, and every post is answered and kept as before, to the letter (design §2)
- ACT-AC24: chosen fields, and a post with others among them, one with a link and one with a second address → only the chosen ones are in the inbox, emails, notices and exports; spam check, filter rules and "who wrote" read those alone; when nothing is left: "Nothing could be read", 400, as for an empty post today (AC24, else default)
- ACT-AC24: `Email` or ` email ` where the list says `email` → the same field, kept as the owner spells it; `interests[]`, `How many`, `Größe`, `<b>` and `__proto__` are names like any other, shown harmless; `Größe` built of other signs is another field (default)
- ACT-AC24: one field sent twice under one name → the first counts, is judged and is kept, as today; sent in two spellings → refused, naming the field, since no choice between them is safe (default); but a field that refuses nothing, of the kind Long, not required and no address, keeps both (phase 5)
- ACT-AC25: two required fields missing or only blanks, a third of the wrong kind → one 422 that names all three in the owner's order: a person gets a page with each label and why, a program `error` and `fields`; neither repeats what was sent, and a form with a page of its own does not lead there (design E26; page not drawn, words default)
- ACT-AC25: Number `400`, `-3`, `+1,5`, `0.5` / `1e5`, `1 000`, `1,000.50`, `-`, `+49 30 1`; Text with a line break inside / only at its end; an optional field left empty → taken / refused; refused / taken; taken (design E27; one comma or point: default)
- ACT-AC25: Email `Ada <ada@b.example>` and `ada@localhost` / `ada`, two addresses, `john doe@b.example` → taken / refused with 422, never with the 400 that names no field; the same for a chosen field `email` of another kind that holds no address (default)
- ACT-AC25: a post that is refused, with the trap filled in and without → the same answer, byte for byte; a complete one with the trap filled in → the usual success, and nothing kept (T14-7 of phase 1)
- ACT-AC25: a refused post → nothing stored, held or counted, no rule's hit, no step, and the sender is not nearer to "writes too often"; one that passes and is then held, or waits over the limit → the answer of an accepted one (design E26, E2)
- ACT-AC25: a file chosen in a listed field → Text keeps its name and "(file not kept)", Email and Number refuse it, nothing chosen counts as missing (default)
- ACT-AC25: a required field that the owner's own form does not have → every message is refused; the visitor reads which field and to tell the owner of the website, the log names form and field, and after saving the page warns of a required field that the last message did not have (default
- ACT-R12: kinds or fields changed after messages came; "Not spam" on an older one, or one that waited is freed → it stays and goes out as it came, and is not judged again (default)
- ACT-R12: the fields are saved while a post is under way, or can't be read → judged by the old list or the new one, never a mix; not taken, "Busy right now", never as if any field were accepted (default)
- ACT-AC23: saving with a name twice (also in other capitals), an empty one, one with a line break, `_redirect`, `_subject`, `_honeypot`, the trap's name, a 51st field, or an empty list → nothing saved, the reason at that row, and all that was typed is still there (design E43, else default)
- ACT-AC23: adding, removing and ordering with a mouse, with the keyboard alone and without a script; "any" chosen and later the list again; two people saving at once → all three ways work; the list was kept; the last one saved stands whole (default)
- ACT-AC23: the sections of a form's settings: saving one → changes nothing of another, also not the spam setting; an old link to the settings opens Basics; without the right, or with another organization's form → refused as every setting is today (default
- ACT-AC26: the trap is renamed → the code to copy has the new name, and with a list the chosen fields; the new name filled in, also with one blank, in the address or in parts → caught, answered as a success; `_honeypot` filled in by an old copy of the code → not caught and not kept; waitlists keep `_honeypot` (design E28)
- ACT-R13: a trap named blank, `_redirect`, `_subject`, like a chosen field, `name`, `email` or `message` in any spelling, or like a field that messages of this form already have filled in → refused with the reason, because every real message would be thrown away unseen (default
- ACT-AC52: something is typed in two sections and one is saved → that one is saved, the browser asks before the other is lost, and nothing of a section that was not open is touched (default)

#### Criteria
- [x] ACT-AC23
- [x] ACT-AC24
- [x] ACT-AC25
- [x] ACT-AC26
- [x] ACT-AC52

### T39 · A ready-made form for any site
Status: done
Covers: ACT-R14, ACT-R15, ACT-AC27, ACT-AC28, ACT-AC29, ACT-AC30, ACT-AC31, ACT-AC51
Depends on: T32, T38
Touches: internal/handler (ready), templates, static/embed.js (new), static/form.css (new), router.go, routes.go, hosted.go, internal/store (forms), e2e
Builder: screen-builder · strict review
Handoff: form.embed.light, dark, copied; form.new; public.form, all states

#### Why
Who has no form yet has to write one. Design: §3, E35, E36, E50 to E52.

#### Rules
- Only pages for visitors may stand in a frame of another site; a test asks every other address.
- Its pictures show the Formward name, which comes with T44.
- The browser tests put it on a page of another origin, one of them with a style sheet of its own that would break a form in the page.

#### Interfaces
Consumes: `fields.Rules`, `fields.Label`, the answer 422 (T38)
Produces: `GET /f/{form}/form`; the part `ready-form`

#### Cases
- ACT-R14: title, button and thank-you text empty / with HTML, 300 letters, right-to-left signs → no heading, "Send", "Thanks, that came through" / shown as typed, as text, and more than 200 letters are refused (default)
- ACT-R14: a new form with "Give me a ready-made form" / "I have my own HTML" → opens on Ready-made form / on Connect; after an error or at the limit the choice is still there (form.new; no criterion, see report)
- ACT-R14: the form accepts any field / a list → asks for name, email and message, all three needed / for the list in its order, with "(optional)" and a field for its kind; the trap is in it, hidden also without the style sheet and out of reach of the keyboard and a screen reader (D13, D14; needed: default
- ACT-AC27: the preview → is the form as saved, changes show after "Save changes"; a message sent in it is a real one, and the page of the settings does not move away (AC27, default)
- ACT-AC27: "Copy the code", also on plain http; a form on hosted that has no address yet → the line with this service's address and the form's id, or it is selected with "Press Ctrl+C"; no code but the notice of Connect (default)
- ACT-AC28: on a page of another origin, with a style sheet that would break a form and a policy that allows our script and frame but no inline style → looks the same and has its height; the message is in the inbox, and one held, trapped or waiting gets the same thank-you (AC28, design E2)
- ACT-AC28: the line twice for two forms, twice for one, run again on the same line, put in after the page has loaded, in the head, or without a form's id → a frame for each line, never two for one; late works; in the head or without an id nothing shows and the browser's console says why (default)
- ACT-AC28: errors open, the text field is pulled larger, text at 200%, zoom at 400%, a column 280 wide, then the short thank-you → the frame grows and shrinks with it, without a bar to scroll and without an end to growing; until it has said its height it is 480 high and can be scrolled (default)
- ACT-AC28: another frame, or the site itself, sends messages like ours; the frame of form A speaks of form B; a height of a billion; an address with `javascript:` → ignored; the frame obeys no message at all and tells the site only its height and the next address, never what was typed (design §3)
- ACT-AC28: a page of the owner's own → the page that holds the line goes there, and one step back leads to the site; an address without a host is one of ours; without our script beside it, or when moving on fails, the thank-you text stays in the frame (design §3, default)
- ACT-AC28: the site forbids our script or frame, or scripts are off → nothing shows, and the guide says so; "Open it" on its own works without a script: sent as any form, then the usual thank-you or "go back" page (design E36; scripts off: default)
- ACT-AC28: who may show it in a frame → any site, without a cookie, as the thank-you and refusal pages of today; every other page of the app may not; looking at the form ten times in a minute uses up nothing of what a visitor may send, and a changed script reaches every site within the hour (default)
- ACT-AC29: each drawn state in light, dark and as the visitor has it, changed while the page is open → matches; the Formward name comes with T44; a form that is deleted, or never was → "This form is closed", the same for both; our data can't be read → "can't be shown right now", never "closed" (design E35, else default)
- ACT-AC29: the answer is "too many tries", "busy" or "too long", or an address that is none on a form that accepts any field → its own sentence above the form, or at the email field; "Check your connection" only when there was no answer (default)
- ACT-AC30: offline, no answer within 30 seconds, a failure of ours, or something that is not our answer → "It was not sent", everything typed is still there, "Try again" sends it; two quick clicks, or a second try after only the answer was lost → one message in the inbox (AC30; the lost answer: default
- ACT-AC30: back from the owner's page, or from another one, while the browser still holds the form → the button can be pressed, never stuck at "Sending…"; the owner took a needed field in while it was open → that field comes into the form, empty and with the focus, and all else stays, so the visitor can finish (lead, 2026-12-28); the owner deleted the form → "This form is closed" above what was typed (default)
- ACT-AC31: with the keyboard alone, and two wrong fields → the focus goes to the first wrong one, each error belongs to its field and is read out; "Sending…" and the thank-you are read out, the focus is on the thank-you; loading never takes the focus from the site; the frame has a name (R15, default)
- ACT-R15: on a phone, and with fields named `action`, `submit`, `name`, `__proto__` or `"><b>` → the page does not zoom in on a field, a number gets the number keys with a comma, and each of these fields is sent, kept and can show its error (default)
- ACT-AC51: a new form with each of the two choices, with an error first, and with a limit reached → the choice is kept, and the form opens on Ready-made form or on Connect (default)

#### Criteria
- [x] ACT-AC27
- [x] ACT-AC28
- [x] ACT-AC29
- [x] ACT-AC30
- [x] ACT-AC31
- [x] ACT-AC51

### T40 · Leave a waitlist with one click
Status: done
Covers: ACT-R20, ACT-R21, ACT-AC42, ACT-AC43, ACT-AC44, ACT-AC45, ACT-AC46
Depends on: none
Touches: internal/store (waitlists, broadcasts), internal/letter, internal/mail, internal/broadcaster, internal/handler (waitlists), templates, router.go, routes.go, hosted.go, internal/takeout, e2e
Builder: adapter-builder, screen-builder · strict review
Sources: research/phase-4-unsubscribe.md
Handoff: public.unsubscribe, all states; waitlist.people.unsub; waitlist.list; waitlist.write; email.waitlist

#### Why
Nobody can leave a waitlist by themselves, and large mail providers ask for it. Design: E37 to E40, E53 to E57.

#### Interfaces
Consumes: nothing
Produces: `store.Leave(list, key, now)`, `store.JoinAgain`, `store.Left(list, email)`, `store.JoinedBy(who)`: the person, or a step of a form; `letter.Letter.Leave`; the two heads of RFC 8058

#### Cases
- ACT-AC44: a mail program sends the one-click post, in either way of writing a form, with no cookie and no origin, or from a webmail page of another site; then the same again → 200 both times, no redirect and no question; the person has left. Where that can't be stored → 503, never 200, and the same post works later (design E37, RFC 8058 §3.2; default for 503)
- ACT-AC44: a mail provider sends 200 of these posts in a minute from one address → all 200 have left; only links that nobody has use up the visitor's limit (default, changes design §3)
- ACT-AC43: a link scanner opens the link or asks for its head, ten times; or posts to it with an empty, unknown or too large body → nothing changes: opening shows the question, without the person's address, and such a post gets 400 (design E37; default for the post)
- ACT-AC43: the button on the page, pressed twice or in two tabs; the link opened again a year later → "You have left the list" each time, with "Join again"; it still works then (default)
- ACT-AC45: a person leaves after a sending picked them, or while their confirmation is owed, and before the email is handed over → not sent, also not later; no try and no email of the month counted. Leaves while the mail server has it → that one may arrive, and is not tried again whatever the server answers (design E38, default for the second)
- ACT-AC45: a sending stops at a restart, at a failed try or because the month's emails are used up, somebody leaves, and it goes on → they get nothing, the sending still ends as "sent", and its total is one lower, as after a removal (default)
- ACT-AC45: a person leaves while "Write to everyone" is open → pressing "Send" sends nothing and names the new number, as today; when all have left, the page says that everyone on this list has unsubscribed, and has no button to send (default)
- ACT-R21: an old list has Hannah@ and hannah@ as two people, and one of the two links is used → both have left. Signing up or joining again brings back the older one alone, so that a sending is one email from then on (design E38, default for coming back)
- ACT-AC42: 54 signed up and 3 of them left → 54 signups, 3 unsubscribed, "Send to 51 people"; the 3 stay in the list with mark and number, the next one is number 55, and the menu and agents still count 54. "Export CSV" and the file with everything have all 54, with a column that says when somebody left, and never the link's key (design E38, §3; default for the counts and the CSV)
- ACT-R21: the owner removes somebody who had left → the address and all they sent are gone and their link does not work; a form's step still doesn't add that address, and signing up there makes them a new person at the end (default)
- ACT-AC46: the address of who left is signed up again, by them or by a stranger, also when the month of the plan is full → back in the old place with what was typed the first time, the website gets the answer of a new person, nothing counts towards the plan's messages, and one confirmation with the link goes out for each time it had left, at most 3 a day, on an install too (design E39, default for the plan and the 3)
- ACT-AC46: "Join again", pressed once or twice, also while a sending is under way → back in the old place, the page says "You are back on the list", no email goes out, and that sending doesn't reach them any more; opening a link never joins (default)
- ACT-R20: somebody from before the update, or whose sign-up waited over the plan's limit → no link before their first email; that email has one, two emails at the same moment have the same one, and an email whose link can't be stored is not sent yet (design §2, default for the last)
- ACT-R20: the head of a confirmation and of a sending, with a line break in the list's name → each of the two heads once, with one https address, and nothing added. On an install whose own address is http → the link in the foot, and neither head (RFC 8058 §3.1; default for http)
- ACT-AC43: a link that is cut, changed, of another list, of another organization's list, of somebody removed, or of a deleted list or organization → "This link does not work", the same page and status for all, and nobody leaves (design E40)
- ACT-R20: a panic, a refused email and a page that can't be made, each for a person with a link → the key is in no log line; the page goes in no frame, no browser keeps it, and its full address is named to no other site (default)
- ACT-R21: a copy from before somebody left is put back, on an install and on hosted → they stay out, and the links in their emails still work. On an empty install nothing can know it, and the guide says so (default)
- ACT-AC42: QA: public.unsubscribe confirm, done, invalid and "You are back on the list" (not drawn), waitlist.people.unsub, waitlist.list, waitlist.write and both emails, at 1280 and 390, on an install and on hosted → as drawn, but an install names no organization, and no email says at which website somebody joined (default)

#### Criteria
- [x] ACT-AC42
- [x] ACT-AC43
- [x] ACT-AC44
- [x] ACT-AC45
- [x] ACT-AC46

### T41 · Give a freebie
Status: done
Covers: ACT-R16, ACT-AC32, ACT-AC33, ACT-AC39
Depends on: T32, T38, T43
Serial with: T39
Touches: internal/store (freebies, replace, whole), internal/handler (freebie, submit, thanks), internal/backup, internal/handler (backup), templates, router.go, routes.go, hosted.go, internal/takeout, own_file_test.go, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: form.freebie, all states; public.thanks.plain, file, link

#### Why
A price list or a guide is the most common reason to leave an address, and it is sent by hand today. A ready-made form with a freebie is this task's. Design: §2, E2, E29, E32 to E34, E69, E70.

#### Interfaces
Consumes: `steps.Doer`, `runs` (T32); `InForce.Has(plan.Freebie)` (T43)
Produces: tables `freebies`, `freebie_files`, `gifts`; `store.Freebie`, `store.Gift`, written by every way in; `GET /f/{form}/thanks`, `/thanks/{key}` and `/file`

#### Cases
- ACT-AC32: a file of exactly 10 MB (10 × 1024 × 1024 bytes), and one with one byte more, with scripts and without → the first is taken; the second is refused with its name and a size that is rounded up, so that it never reads "is 10 MB. Choose a file up to 10 MB" (AC32; default for the count and the rounding, design E34)
- ACT-AC32: the upload is cut off, the service stops in the middle of it, the file is empty, none was chosen, or two people save at the same moment → a freebie is always one whole file with its own name and size; what is not whole changes nothing, and the page says that nothing was kept (default, design E34)
- ACT-AC32: the disk is full, or the data file can't be written → the page says that the file was not kept and that it isn't the file's fault; the freebie from before is still given, and messages still come in (default, design E34)
- ACT-AC32: a file's name with foreign letters, an emoji, quotes, a line break, a sign that turns the reading direction, a path of Windows or of Linux, 300 signs, or nothing but dots → the download has the last part of the path without what can't be seen, shortened before its ending; with nothing left it is called "freebie" with its ending; no name adds a head to the answer (default, design E34)
- ACT-AC32: a program or a script, also as "Setup.EXE", "list.pdf.exe", "setup.exe." or under the name of a PDF; a zip; an HTML page → programs and scripts are refused and the page says to give a link; the other two are taken and only ever downloaded (design E34; default for the zip, the endings and the look at the first bytes, design E34)
- ACT-AC32: a link with http or https; one with another scheme, without a host, with a line break or a password in it → the first two are kept as typed, the others are refused at the field; we never call the link ourselves (default)
- ACT-AC32: a member, somebody signed out, somebody of another organization, or a page of another site sends 10 MB → refused as everywhere, before the file is read; every other page of the admin still refuses more than 64 KB (default; design §3)
- ACT-AC33: a message is let in on arrival → a page with the file's name and size, or the link; "Download" gives the same bytes, never shown in the browser and kept in no cache on the way; both work until the key is 30 days old, and after that the page asks to fill in the form again (AC33, design E33, E34)
- ACT-AC33: a message is held, caught by the trap field, or waits over the plan's limit → the plain page, the same for the three, without a word why; a key that nobody has shows the same page, and its file is not there (design E2; design E2 for the waiting one and the unknown key)
- ACT-AC33: the page is open or was kept, and the freebie is replaced; removed, also with a new one added; the form is deleted; or somebody is in the middle of a slow download → the new one; "This is no longer given"; as for a form that isn't there; the download is all of the old file or visibly broke off, and holds up nobody who writes (default, design E33)
- ACT-AC33: the form has a page of the owner's own, or the site names one with `_redirect` → the visitor lands there, and the freebie comes by email alone; without email too, the section says that nobody gets it (design E32; default for `_redirect`)
- ACT-AC33: the form is sent by a script, or is a ready-made one → the script's answer names the page with the freebie, for every message of that form alike, held and trapped ones too; the ready-made form shows the freebie under its thank-you text (default, design E70; shared with T39)
- ACT-AC33: the email goes out later, went out, failed, is not set up, is not in the plan, or none is left this month → "We also send it to …" in the first two, not a word about an email in the others; the sentence is the same for an address that asked before, so that nobody learns whose address is known (default, design E69)
- ACT-R16: the plan loses the freebie, or can't be read, while somebody has the page or a key → what was given stays reachable for its 30 days; who comes after it is lost sees the plain page, and gets nothing later when it is back; while the plan can't be read, the page is plain and the email waits (design E12, E13; design E12 for the keys)
- ACT-AC39: a freebie of 10 MB in a downloaded backup, one of a command, a copy of one organization and the file with everything → each holds the same bytes under a name every computer takes; put back on an install and on hosted the page gives them, and keys from before still work; the file with everything has no key in it (AC39; default for the keys)
- ACT-AC39: a copy larger than 100 MB is put back; the upload breaks off; there is no room for it → taken without being held in memory; nothing changes and nothing is left on the disk; refused before it is read, naming what is missing, with enough room kept that messages still come in (design §2; design §2 for the room)

#### Criteria
- [x] ACT-AC32
- [x] ACT-AC33
- [x] ACT-AC39

### T42 · The freebie by email, and who got it
Status: done
Covers: ACT-R17, ACT-R18, ACT-AC34, ACT-AC35, ACT-AC36, ACT-AC37, ACT-AC38
Depends on: T35, T41
Touches: internal/letter, internal/mail, internal/steps, internal/store (gifts), internal/handler (freebie), templates, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: email.freebie.file, link; form.recipients.none, filled, failed

#### Why
The page is closed quickly; the email stays. And the owner wants to know who has it. Design: E29 to E33, E71.

#### Interfaces
Consumes: `store.Gift`, `gifts` (T41); the part `runs` (T35)
Produces: `letter.Name(typed)`, what of a typed name may stand in an email to a stranger; the waitlists' emails use it too

#### Cases
- ACT-AC34: a freebie that is a file, and one that is a link, in light, in dark and as plain text → the owner's subject and text, one button that gives the freebie through our own address, the same words in both versions, and the foot names the form (AC34; design E71 for the foot and the button's words)
- ACT-AC34: `{{name}}` and `{{email}}` in the subject and the text, no name given, `{{position}}` or a blank we don't know, and a subject or text left empty → filled in; "Hi," without a gap; stays as typed; not saved, and the field says so. Nothing typed adds a head to the email (default)
- ACT-AC34: while the email waits the freebie is replaced, its text is changed, it is removed, the form is deleted, or the plan loses it → the email goes out as the freebie is now; in the last three none goes, and where the message is still there it says why (design E8, E11, E12)
- ACT-AC35: a held message, and one that waited over the plan's limit, are let in after days; the service stops right after either → one email each, whose key works for 30 days from then (design E29, E1; default for the start of the 30 days)
- ACT-AC35: a message is marked as spam while its email waits, and later "Not spam"; a message without an address is let in → left out, then sent once; the other says that there was no address (design E10; default for the second)
- ACT-AC36: one address asks five times, one after another and all at once, with other capitals, blanks around it, or something behind a "+" → one email, and the page shows the freebie each time (AC36, design E30; design E30 for the "+")
- ACT-AC36: the address asks again after its email failed or was left out; after its 30 days are over; after the freebie was removed and a new one added; after the message with its email was deleted → one new email each time; while the first one waits or its key works, none (default, design E30)
- ACT-R17: a stranger's address is typed into many forms, of one and of several organizations of the hosted service, together with sign-ups to waitlists → all of these share the few emails a day that one address gets; the rest are left out for good and say so, and the messages are in the inbox (default, design E30)
- ACT-R17: an organization of the hosted service sends its own form with thousands of strangers' addresses → one email each until the month's emails are used up, then none; an exception that takes the freebie from this organization ends it at the next message (default, design E30; T43)
- ACT-AC37: "Elif Demir", "Dr.Who", "O'Brien", "Ayşe-Nur Yılmaz", an emoji, a name of 60 signs → in the greeting, and so that no email program makes a link of it; one of 61 signs, with a line break, a slash, "www.", an "@", "shop.example" also with a look-alike dot or a hidden sign in it → the greeting goes without a name (design E31)
- ACT-AC37: the same names in the subject, the plain version, a waitlist's confirmation and an email to everyone → the same rule in each; a real name of 61 to 100 signs, which stood there shortened until now, is left out from now on (design E31)
- ACT-AC38: nobody yet; three people; one whose email failed; one without an address; one who asked four times; a name made of markup → the drawn states; "No address"; one line with the latest time; shown as typed, never run (AC38; default for the last three)
- ACT-AC38: "Send again" is pressed twice, by two people, or while a try is under way → one email with a key that begins anew, and the old key keeps its time; only a line whose email failed or was left out has the button (design E7, E33; default for whom, design E30)
- ACT-AC38: "Send again" when no email is left this month, email is not in the plan or not set up, the address had its emails of the day, or the freebie is gone → nothing is sent or counted, the page says which it is, and the button stays (default)
- ACT-R18: the month's emails are used up between the page and the email → no email, also not on the 1st; the line and the message say why; "Send again" sends it once there is room, and the page the visitor has open no longer speaks of an email after it is loaded again (PAY-E15, design E69)
- ACT-R18: a copy in which emails of the freebie waited is put back → none goes out by itself; each is listed as not sent, with "Send again" (design E44)
- ACT-AC37: a typed name with a phone number in it → the greeting goes without the name (design E31)

#### Criteria
- [x] ACT-AC34
- [x] ACT-AC35
- [x] ACT-AC36
- [x] ACT-AC37
- [x] ACT-AC38

### T43 · A plan says what is in it
Status: done
Covers: ACT-R23
Depends on: none
Touches: internal/plan, internal/pay, internal/service, internal/cli, internal/hosted (plan page), internal/handler (limits), e2e/support/hostedfolder, docs/hosted.md
Builder: logic-builder · strict review

#### Why
A plan can only switch agents on and off. Three more switches, and one place to ask, so that no page decides by itself. Design: §2, §3, E12, E13, E72.

#### Rules
- What a plan includes stands in no file of this repository; tests make plans up.

#### Interfaces
Consumes: nothing
Produces: `plan.Feature` (`Agents`, `Twenty`, `Freebie`, `OwnName`), `InForce.Has(Feature) bool`; the settings `twenty`, `freebie`, `own_name` of a product in Stripe; the part `not-in-plan`

#### Cases
- ACT-R23: a product in Stripe with `twenty`, `freebie` and `own_name` as yes or no, in each combination → the plan's page, the cards to choose from, the page before a change and the commands say the same of each, and one question answers for all of them (design §3)
- ACT-R23: a product from before, without the three settings → read as no, and not a mistake; every other limit and price of the list is taken over as before; `plan check` names what is not set; the guide says to update the service first and to set them after, since the version before refuses a list with a setting it doesn't know (default, design §3)
- ACT-R23: a setting that says "Yes", "true", "1" or nothing, or one with blanks around it → the first four are mistakes with the plan, the setting and the value named, and nothing of the list is taken; blanks don't matter (as `agents` today)
- ACT-R23: an extra with one of the three settings → a mistake: an extra adds numbers only (default)
- ACT-R23: a plan loses a switch in Stripe in the middle of a month → whoever has it is without it at the next message, nothing of theirs is deleted, no message waits because of it, and what they set up says "Not in your plan" (design E12; default for "at once", as the limits today)
- ACT-R23: a plan gains a switch → it holds at once; what was left out before stays left out (design E12)
- ACT-R23: an owner chooses a smaller plan without one of the three, cancels, or doesn't pay → the page names what stops before they agree; it holds until the day the change begins, and not a message longer (default, as for agents; design E22 of phase 3)
- ACT-R23: an exception gives one organization one of the three, or takes it away, until a last day → it holds through that day in UTC, then the plan again; the others of the plan don't notice; its page says what was agreed (default, design §3)
- ACT-R23: an exception from before the update, and one that doesn't name the three → the plan's answer stands (default, design §3)
- ACT-R23: a plan can't be read → the answer is "can't say", never "no": no page says "Not in your plan", steps wait, and the page says that something is missing (design E13)
- ACT-R23: without Stripe a new plan is made with a command that leaves one of the three out; an existing plan is changed without naming them → the first is refused and names what is missing; the second leaves them as they are (default, as the other settings today)
- ACT-R23: what isn't in the plan, seen by an owner, an admin and a member → "See plans", which leads to a plan that has it; whom to ask; nothing about plans; where no plan on sale has it, no button that leads nowhere (AC48; default for the last)
- ACT-R23: a switch added later that a page, a command, the exception or the list from Stripe doesn't know → a test fails and names the place (default)
- ACT-R23: agents, in the plan and not → every answer as before this task, on the pages and to an agent (default)
- ACT-R23: an install is asked for each of the three → yes, without a look at any plan (R23)

#### Criteria
- [x] ACT-R23, for the plan page and the commands

### T44 · Without the Formward name
Status: done
Covers: ACT-R19, ACT-AC40, ACT-AC41
Depends on: T39, T42, T43
Touches: internal/store (settings), internal/handler (branding, thanks, ready), internal/letter, templates, internal/hosted (organization settings), e2e
Builder: screen-builder · strict review
Handoff: settings.branding, all states; public.thanks.nobrand; public.form.nobrand; email.freebie.nobrand

#### Why
A business wants its own name in front of its customers. Design: E42, E71, E73.

#### Rules
- On hosted this takes the place of GRD-D9, whose tests are judged by name.

#### Interfaces
Consumes: `ready-form` (T39); `InForce.Has(plan.OwnName)` (T43)
Produces: the part `made-with`, the one place the name stands in front of visitors

#### Cases
- ACT-AC40: an install that is new, and one that was only updated → the switch is off; switched on it stays on over a restart and an update (design E42)
- ACT-AC40: an organization of the hosted service, new or from before → the switch is on; an owner or admin with a plan that has it can switch it off; a member has no such page (design E42; default for who, as the organization's name)
- ACT-AC40: the plan doesn't have it → the drawn box, and the switch can't be moved; a request made by hand is refused and changes nothing (AC48; default for the second)
- ACT-AC41: the name on, and off, in every place a visitor sees: the thank-you page with and without a freebie, the ready-made form in all its states, the freebie's email, a waitlist's confirmation and an email to everyone → once in each, or in none, also not in the tab's title, its icon or the plain version (AC41)
- ACT-AC41: a place for visitors that is added later and doesn't ask the one part → a test fails and names it (default)
- ACT-AC41: emails to the organization's own people, and the pages behind the sign-in → keep the Formward name, whatever the switch says (default)
- ACT-AC41: the owner's own text, form or organization has the word "Formward" in it → it stays: the switch is about our line, not about the word (default)
- ACT-AC41: the top of a freebie's email with the name off, on hosted and on an install → the organization's name; the form's name (picture `email.freebie.nobrand`; design E71 for the install)
- ACT-AC41: a form without a page of its own on hosted, and the old common thank-you address → visitors land on the form's own page, which goes by its organization's switch; the old address still says thanks, without any name (default, design E71)
- ACT-R19: the switch is moved while a visitor has the thank-you page or a ready-made form open → what is open stays until it is loaded again; the form can still be sent, and the page after it goes by the switch as it is then (default)
- ACT-R19: the switch is moved while emails wait, or in the middle of a sending to a waitlist → each email goes by the switch at the moment it is sent (default)
- ACT-R19: two people have the page, and both press for "off" → it is off: a press says what it shall be, and never turns it round (default)
- ACT-R19: the plan loses the switch, or an exception for it ends, and it comes back later → the name shows from then on; what the owner had chosen is kept, and holds again without a click (design E12; default for the return)
- ACT-R19: the switch or the plan can't be read → the visitor's page and email come all the same, without the name (default)
- ACT-R19: a copy is put back with the switch in it; one from before that has none → as in the copy; as the kind of service begins (default)
- ACT-R19: "Made with Formward" is clicked → our public site in a new tab, with nothing in the address that says from whom; an install's leads to the same place (default)

#### Criteria
- [x] ACT-AC40
- [x] ACT-AC41

### T45 · End the emails to an outside address
Status: done
Covers: ACT-R22, ACT-AC47
Depends on: T34, T40
Touches: internal/hosted (notify), internal/handler (steps), internal/letter, internal/service, templates, e2e
Builder: adapter-builder · strict review

#### Why
Somebody who agreed once to get a form's emails can only ask the organization to stop. Design: E41.

#### Rules
- The page has the shape of `public.unsubscribe`; it is shown to the owner in a picture with the plan's other undrawn states.

#### Interfaces
Consumes: `handler.StepPage` (T34); the page and the link in the foot (T40)
Produces: nothing

#### Cases
- ACT-AC47: an outside address that said yes gets a message → its email has a link in the foot, also as plain text. Opening it any number of times changes nothing; its button ends the emails, and the form's step says that this address said no (design E41)
- ACT-R22: the address is on two forms of the organization, once in capitals, and the link in an email of one form is used → the emails of both end, the page says so before the button, and both steps say it, as the yes was for all forms (ORG-AC36, default)
- ACT-R22: two organizations write to the same address, and it ends the emails of one → the other's go on, and its page and steps say nothing of it (ORG-AC36)
- ACT-R22: an email waits or is to be tried again when the no comes → left out with the reason, not counted, and "Try again" doesn't send it; one that the mail server already has may arrive (design E41, default)
- ACT-R22: the form is saved again, or another form gets the address, after the no → no question goes out by itself; only the button in the step sends one, and the address gets at most 3 emails of that kind a day from one organization, as today (design E41 says once; default)
- ACT-R22: the address says yes again → messages that came after that yes go there, none from between; the link in an old email ends them again (default)
- ACT-R22: the form is deleted or writes elsewhere by now, and the link in an old email is used → the no is kept, and a form that gets the address later says so (default)
- ACT-R22: somebody who had said yes is a member of the organization by now and uses an old link → nothing changes; the page says that they belong to the organization, and that the address is changed in the form. Emails to members never have the link (default)
- ACT-AC47: the no can't be stored → an error page, never "You get no more emails". Whether there is a no can't be read when an email is to go → the email waits (design E13, default)
- ACT-R22: an address that said yes before the update, and two messages at the same moment → each email has a link, the same one in both; an email whose link can't be stored waits (default)
- ACT-R22: a link that is cut, changed, of a deleted organization, or the link that once asked for the yes → "This link does not work", the same for all; and the link that ends emails never says yes (design E40, default)
- ACT-R22: the button's post comes from another site's page; an email's head is read → the post is refused, and the email has none of the heads for mail programs, because it tells of one message and is no list (design E41, default)
- ACT-R22: the organization is put back from a copy from before the no → the no stays, and the step still has the address and says so (default)
- ACT-R22: a failed email or a panic with such a link → the key is in no log, no export and no tool of an agent, and its page is kept by no browser and names its address to no other site (default)
- ACT-R22: an install writes to any address → its email has "Change it" as before, no link to end the emails, and there is no such page (design E41)
- ACT-AC47: QA: the page in its four states (question, done, does not work, belongs to the organization), the email and the step after a no, on hosted, at 1280 and 390 → as in the picture that the owner was shown (task rule)

#### Criteria
- [x] ACT-AC47

### T46 · The whole of it, on both kinds of service
Status: done
Covers: ACT-AC48, ACT-AC50
Depends on: T36, T37, T42, T44, T45
Touches: main_test.go and the tests of the whole service, e2e, docs, README.md
Builder: screen-builder · strict review

#### Why
Each part is tested alone. Here one message goes all the way: from another site's ready-made form through every kind of step to the freebie and back out of the waitlist, on an install, on hosted, after an update from the last released version, and with the service stopped at random. Design: §5.

#### Interfaces
Consumes: everything above
Produces: nothing

#### Cases
- ACT-AC48: a plan without Twenty, the freebie and the name off, for an organization that had all three set up → each page says "Not in your plan", with "See plans" for the owner and whom to ask for an admin; the steps, the connection, the file and who got it are still there (AC48, design E12)
- ACT-AC48: a message comes in under that plan → Twenty's step and the freebie are left out and say so on the message and to an agent; every other step is done, and the visitor has the plain page with the Formward name (design E12)
- ACT-AC48: the plan loses the three while messages, a download and emails are under way → each run is done whole or left out with its reason; none is half done, none fails (design E12; shared with T43)
- ACT-AC48: the owner takes a plan that has them again → the next message brings all of it, without setting anything up; what was left out is not sent by itself (design E12)
- ACT-AC48: two organizations at once, one with the three and one without, with the same visitor's address → each as its own plan says, and neither shows what the other gave (default)
- ACT-AC48: on hosted, a ready-made form on a page of another site is filled in → the message is in the inbox, in Twenty, Slack, Discord and a webhook, the person on the waitlist, the freebie on the page and in one email; the message shows each; the emails counted are exactly those that went out (Done when, design §5)
- ACT-AC48: the same with one side away → that step alone fails, its page and message say so, "Try again" does only that one; then the person leaves the waitlist with one click and gets no more of its emails, but still their freebie (Done when)
- ACT-AC48: the hosted service is updated with the data of the version before, and Stripe's products have no such switches yet → it starts, nobody loses a limit or a price, the three are "no", and setting them in Stripe brings them without a restart (default, design §3)
- ACT-AC50: every page, email, agent tool, command, setting and guide of an install is read → none names a plan, a limit or "See plans"; the guides of the hosted service are apart (AC50)
- ACT-AC50: the whole way on an install, with every kind of step, a freebie of 10 MB and more messages than any plan has → all done, nothing counted or left out (AC50, R23)
- ACT-AC50: the whole way on an install without email set up → every step but the emails is done; those say what is missing; the page gives the freebie and promises no email (AC50, picture `form.freebie.nomail`)
- ACT-AC50: an install of the last released version with every setting of its example, forms with an email, a chat and a page, held messages and a waitlist, is updated → one message to each form brings the same email, notice and page as before, visitors see no Formward name, and nobody has to touch a setting (R4, design §2 and §5)
- ACT-AC50: that update is stopped in the middle and started again, and a backup of the old version is put back into the new one → each old setting is one step, never none or two (design §2)
- ACT-AC50: the service is stopped at random while messages come in on arrival, by "Not spam" and by being freed → afterwards each step ran once or says why not, each address has at most one freebie email, and no visitor was told of one that did not go; the chance can be repeated from its number (design §5; an email handed over and never confirmed counts as sent)
- ACT-AC50: hostile field names, names, addresses and a hostile file name go all the way → shown as text on every page, in every email, note and exported file; no head, link or script comes of them (default)
- ACT-AC50: every new page and the visitor's pages on a phone, in dark, with a keyboard alone and with long foreign names → readable, nothing cut off, every button in reach (default)

#### Criteria
- [x] ACT-AC48
- [x] ACT-AC50
