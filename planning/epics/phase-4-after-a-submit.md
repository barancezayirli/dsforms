# Phase 4 — After a submit
Status: Draft
Spec: specs/after-a-submit.md · Design: designs/phase-4-after-a-submit.md · Handoff: the pictures in design/batch-1 (message), batch-3, batch-4 (branding) and batch-5
Done when: a message sent through a ready-made form on another site lands in the inbox, in a Twenty contact, in Slack and on a waitlist; the visitor has the freebie on the page and by email; the message shows all of it, one step that failed is tried again; and somebody leaves the waitlist with one click. On an install and on hosted.

## Background
First the list of steps and its runs, because everything else is a kind of step. Beside it what does not need them: Twenty tried for real, the fields, leaving a list, the plan's switches. Then the pages, then what builds on two of them. Existing installs keep doing exactly what they do.

It starts when phase 3 is merged: both change the forms' settings, the plan page and the rounds of the hosted service.

## Waves
- W1: T32 ∥ T33 ∥ T38 ∥ T40 ∥ T43      (T32 owns the messages' tables and everything that sends; T33 internal/twenty and internal/reach; T38 the forms' columns and submit_fields; T40 the waitlists; T43 internal/plan, pay and service)
- W2: T34 ∥ T35 ∥ T39 ∥ T41 ∥ T45      (T34 owns After a submit; T35 the open message and get_submission; T39 the ready-made form; T41 the freebie and the thank-you page; T45 hosted's outside addresses)
- W3: T36 ∥ T37 ∥ T42      (T36 owns Twenty's pages; T37 the waitlist's own step; T42 the freebie's email and who got it)
- W4: T44
- W5: T46

### T32 · Steps: every one is written down and tried again
Status: todo
Covers: ACT-R1, ACT-R2, ACT-R4, ACT-R7, ACT-AC5, ACT-AC6, ACT-AC7, ACT-AC8, ACT-AC12, ACT-AC14
Depends on: none
Touches: internal/store, internal/steps (new), internal/handler (submit, owed, quarantine, limits), internal/hosted (background), internal/webhook, internal/mail, main.go, routes.go, internal/takeout, AGENTS.md §3
Builder: adapter-builder · strict review

#### Why
A notice that fails for a message that just arrived is lost today, and each new kind of step would need its own way of trying again. The pages stay as they are in this task: the three old settings are steps underneath. Design: §1, §2, E1 to E13, E44.

#### Rules
- One list says which kinds there are; a kind without somebody to do it fails a test.
- Phase 1's to 3's tests about notices, held and freed messages hold unchanged, apart from what they read out of the old columns.

#### Interfaces
Consumes: nothing
Produces: tables `steps`, `runs`; `store.Step`, `store.Run`, `store.Steps(form)`, `store.SaveSteps(form, []Step)`, `store.DueRuns(now, after)`, `ClaimRun`, `RunDone`, `RunFailed`, `RunLeftOut`, `AgainRun`; `steps.Runner{Do map[string]Doer}` with `Message(id)` and `Due(now)`; `steps.Doer`, `steps.Outcome`

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC5
- [ ] ACT-AC6
- [ ] ACT-AC7
- [ ] ACT-AC8
- [ ] ACT-AC12
- [ ] ACT-AC14

### T33 · Twenty: every call we need, tried and recorded
Status: todo
Covers: ACT-R8, ACT-AC17, ACT-AC18, ACT-AC49
Depends on: none
Touches: internal/reach (new), internal/webhook, internal/twenty (new), internal/twenty/twentytest (new), internal/hosted, AGENTS.md §3
Builder: adapter-builder · strict review
Sources: research/phase-4-twenty.md

#### Why
What we know of Twenty is read from its code. Before a page is built on it, each call is made against a throwaway Twenty on this computer with made-up people, today's version and the oldest we support, and what it answered becomes the one our tests run against. Design: §3, E14 to E23.

#### Rules
- Never the owner's own Twenty. The throwaway one is removed afterwards.
- The guard is moved, not copied: `webhook` uses it from its new place, and its tests move with it.

#### Interfaces
Consumes: nothing
Produces: `reach.Guard`, `reach.Client(Guard)`; `twenty.Client` with `Check(ctx) (Rights, error)`, `Fields(ctx) ([]Field, error)`, `Save(ctx, Person) (Saved, error)`; `twenty.ErrLost`, `ErrMayNot`, `SlowDown{Until}`; `twentytest.New(t)`

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC17
- [ ] ACT-AC18
- [ ] ACT-AC49

### T34 · After a submit: choose the steps
Status: todo
Covers: ACT-R3, ACT-R5, ACT-AC1, ACT-AC2, ACT-AC3, ACT-AC4, ACT-AC9, ACT-AC10
Depends on: T32
Touches: internal/handler (forms, steps), templates, static/app.js, static/app.css, internal/roles, routes.go, e2e
Builder: screen-builder · strict review
Handoff: form.actions.none, several, off, failing; form.action.pick, email, webhook, discord, page, errors, worked, failed; form.settings.basics; form.connect.nopage

#### Why
An owner can only fill in one address, one webhook and one page. Here they see and build the list. Slack's page has Discord's shape, with the steps to get the address. Design: §3, E8, E9, E43.

#### Interfaces
Consumes: `store.Steps`, `store.SaveSteps`, `steps.Doer` (T32)
Produces: the parts `step`, `step-kind` and `connection` in templates/parts.html; `handler.StepPage(kind)`, the one list of kinds with their page

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC1
- [ ] ACT-AC2
- [ ] ACT-AC3
- [ ] ACT-AC4
- [ ] ACT-AC9
- [ ] ACT-AC10

### T35 · What happened next, on each message
Status: todo
Covers: ACT-R6, ACT-AC11, ACT-AC13
Depends on: T32
Touches: internal/handler (submissions), templates (the open message), internal/mcpserver, e2e
Builder: screen-builder · strict review
Handoff: batch-1 message

#### Why
Whether a notice went out is nowhere to be seen today. Design: §1, E4 to E8, E10.

#### Interfaces
Consumes: `store.Run`, `AgainRun`, `steps.Runner.Message` (T32)
Produces: the part `runs` in templates/parts.html; `store.RunsOf(message)`

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC11
- [ ] ACT-AC13

### T36 · Save the person in Twenty
Status: todo
Covers: ACT-R9, ACT-R10, ACT-AC15, ACT-AC16, ACT-AC19, ACT-AC20
Depends on: T33, T34, T43
Touches: internal/store (connections), internal/handler (twenty), internal/steps, templates, routes.go, internal/takeout, docs, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: connect.twenty.off, on, lost, fields; form.action.twenty

#### Why
Whoever works in Twenty copies people over by hand. Design: §2, §3, E12, E15 to E23.

#### Interfaces
Consumes: `twenty.Client` (T33); `handler.StepPage`, `connection` (T34); `InForce.Has(plan.Twenty)` (T43)
Produces: table `connections`; `store.Connection`, `store.TryMissed(kind)`

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC15
- [ ] ACT-AC16
- [ ] ACT-AC19
- [ ] ACT-AC20

### T37 · Put the person on a waitlist
Status: todo
Covers: ACT-R11, ACT-AC21, ACT-AC22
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
- to be written before approval

#### Criteria
- [ ] ACT-AC21
- [ ] ACT-AC22

### T38 · Choose which fields a form accepts
Status: todo
Covers: ACT-R12, ACT-R13, ACT-AC23, ACT-AC24, ACT-AC25, ACT-AC26
Depends on: none
Touches: internal/fields (new), internal/store (forms), internal/handler (submit_fields, submit_refused, forms), templates, static/app.js, internal/takeout, e2e, AGENTS.md §3
Builder: logic-builder, screen-builder · strict review
Handoff: form.fields.any, list, errors; form.connect.html

#### Why
A form keeps whatever is sent to it, and nobody can say that a field is needed (issue #30). Design: E26 to E28, E43.

#### Interfaces
Consumes: nothing
Produces: `fields.Rules`, `fields.Field{Name, Kind, Required}`, `Rules.Judge`, `fields.Label(name)`; `store.FieldRules(form)`; the answer 422 with `{"error", "fields": {name: why}}`; `store.Form.Trap`

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC23
- [ ] ACT-AC24
- [ ] ACT-AC25
- [ ] ACT-AC26

### T39 · A ready-made form for any site
Status: todo
Covers: ACT-R14, ACT-R15, ACT-AC27, ACT-AC28, ACT-AC29, ACT-AC30, ACT-AC31
Depends on: T38
Touches: internal/handler (ready), templates, static/embed.js (new), static/form.css (new), router.go, routes.go, hosted.go, internal/store (forms), e2e
Builder: screen-builder · strict review
Handoff: form.embed.light, dark, copied; form.new; public.form, all states

#### Why
Who has no form yet has to write one. Design: §3, E35, E36.

#### Rules
- Only the form's own page may stand in a frame of another site; a test asks every other address.
- The browser tests put it on a page of another origin, one of them with a style sheet of its own that would break a form in the page.

#### Interfaces
Consumes: `fields.Rules`, `fields.Label`, the answer 422 (T38)
Produces: `GET /f/{form}/form`; the part `ready-form`

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC27
- [ ] ACT-AC28
- [ ] ACT-AC29
- [ ] ACT-AC30
- [ ] ACT-AC31

### T40 · Leave a waitlist with one click
Status: todo
Covers: ACT-R20, ACT-R21, ACT-AC42, ACT-AC43, ACT-AC44, ACT-AC45, ACT-AC46
Depends on: none
Touches: internal/store (waitlists, broadcasts), internal/letter, internal/mail, internal/broadcaster, internal/handler (waitlists), templates, router.go, routes.go, hosted.go, internal/takeout, e2e
Builder: adapter-builder, screen-builder · strict review
Sources: research/phase-4-unsubscribe.md
Handoff: public.unsubscribe, all states; waitlist.people.unsub; waitlist.list; waitlist.write; email.waitlist

#### Why
Nobody can leave a waitlist by themselves, and large mail providers ask for it. Design: E37 to E40.

#### Interfaces
Consumes: nothing
Produces: `store.Leave(list, key, now)`, `store.JoinAgain`, `store.Left(list, email)`, `store.JoinedBy`; `letter.Letter.Leave`; the two heads of RFC 8058

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC42
- [ ] ACT-AC43
- [ ] ACT-AC44
- [ ] ACT-AC45
- [ ] ACT-AC46

### T41 · Give a freebie
Status: todo
Covers: ACT-R16, ACT-AC32, ACT-AC33, ACT-AC39
Depends on: T32, T43
Touches: internal/store (freebies), internal/handler (freebie, submit, thanks), internal/backup, internal/handler (backup), templates, router.go, routes.go, hosted.go, internal/takeout, own_file_test.go, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: form.freebie, all states; public.thanks.plain, file, link

#### Why
A price list or a guide is the most common reason to leave an address, and it is sent by hand today. Design: §2, E2, E29, E32 to E34.

#### Interfaces
Consumes: `steps.Doer`, `runs` (T32); `InForce.Has(plan.Freebie)` (T43)
Produces: tables `freebies`, `freebie_files`, `gifts`; `store.Freebie`, `store.Give(message, now) (Gift, error)`; `GET /f/{form}/thanks/{key}` and `/file`

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC32
- [ ] ACT-AC33
- [ ] ACT-AC39

### T42 · The freebie by email, and who got it
Status: todo
Covers: ACT-R17, ACT-R18, ACT-AC34, ACT-AC35, ACT-AC36, ACT-AC37, ACT-AC38
Depends on: T35, T41
Touches: internal/letter, internal/mail, internal/steps, internal/store (gifts), internal/handler (freebie), templates, e2e
Builder: adapter-builder, screen-builder · strict review
Handoff: email.freebie.file, link; form.recipients.none, filled, failed

#### Why
The page is closed quickly; the email stays. And the owner wants to know who has it. Design: E29 to E33.

#### Interfaces
Consumes: `store.Give`, `gifts` (T41); the part `runs` (T35)
Produces: `letter.Name(typed)`, what of a typed name may stand in an email to a stranger

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC34
- [ ] ACT-AC35
- [ ] ACT-AC36
- [ ] ACT-AC37
- [ ] ACT-AC38

### T43 · A plan says what is in it
Status: todo
Covers: ACT-R23
Depends on: none
Touches: internal/plan, internal/pay, internal/service, internal/cli, internal/hosted (plan page), internal/handler (limits), e2e/support/hostedfolder, docs/hosted.md
Builder: logic-builder · strict review

#### Why
A plan can only switch agents on and off. Three more switches, and one place to ask, so that no page decides by itself. Design: §2, §3, E12, E13.

#### Rules
- What a plan includes stands in no file of this repository; tests make plans up.

#### Interfaces
Consumes: nothing
Produces: `plan.Feature` (`Agents`, `Twenty`, `Freebie`, `OwnName`), `InForce.Has(Feature) bool`; the settings `twenty`, `freebie`, `own_name` of a product in Stripe; the part `not-in-plan`

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-R23, for the plan page and the commands

### T44 · Without the Formward name
Status: todo
Covers: ACT-R19, ACT-AC40, ACT-AC41
Depends on: T39, T42, T43
Touches: internal/store (settings), internal/handler (branding, thanks, ready), internal/letter, templates, internal/hosted (organization settings), e2e
Builder: screen-builder · strict review
Handoff: settings.branding, all states; public.thanks.nobrand; public.form.nobrand; email.freebie.nobrand

#### Why
A business wants its own name in front of its customers. Design: E42.

#### Interfaces
Consumes: `ready-form` (T39); `InForce.Has(plan.OwnName)` (T43)
Produces: the part `made-with`, the one place the name stands in front of visitors

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC40
- [ ] ACT-AC41

### T45 · End the emails to an outside address
Status: todo
Covers: ACT-R22, ACT-AC47
Depends on: T32
Touches: internal/hosted (notify), internal/letter, internal/service, templates, e2e
Builder: adapter-builder · strict review

#### Why
Somebody who agreed once to get a form's emails can only ask the organization to stop. Design: E41.

#### Rules
- The page has the shape of `public.unsubscribe`; it is shown to the owner in a picture with the plan's other undrawn states.

#### Interfaces
Consumes: `runs` (T32)
Produces: nothing

#### Cases
- to be written before approval

#### Criteria
- [ ] ACT-AC47

### T46 · The whole of it, on both kinds of service
Status: todo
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
- to be written before approval

#### Criteria
- [ ] ACT-AC48
- [ ] ACT-AC50
