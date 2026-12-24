# Phase 2 — Organizations and plans
Status: Approved (owner, 2026-12-22)
Spec: specs/organizations.md · Design: designs/phase-2-organizations.md · Handoff: design/brief.md and the pictures in design/batch-2 and batch-4
Done when: someone signs up on a hosted copy, makes an organization, invites a colleague, and both read its messages; over the limit new messages wait; and a self-hosted install shows none of it.

## Background
The hosted service is many installs in one program: each organization has its own database and runs today's pages on it. First the code is parted so that accounts can live elsewhere, and links can name an organization. Then the main database and the front door. Then what people see.

No real plan number stands here or in a test. Where a case needs one, the test makes up a small plan.

## Waves
- W1: T1 ∥ T4      (T1 owns internal/store and what is moved out of it; T4 is a new leaf)
- W2: T3 ∥ T2      (T3 owns internal/service and internal/cli; T2 owns templates and links)
- W3: T5 ∥ T6      (T5 owns main.go and hosted.go; T6 owns internal/webhook, and wires its guard after T5 has merged)
- W4: T7 ∥ T8      (T7 owns the account pages; T8 the roles in handler and mcpserver)
- W5: T9 ∥ T10      (T9 owns organizations and members; T10 what waits in store and submit)
- W6: T11 ∥ T12      (T11 owns tokens and OAuth; T12 the limits and usage pages)
- W7: T13 ∥ T14      (T13 owns the background and backups; T14 the limit emails, and a check of all five)
- W8: T15      (two organizations against each other, over everything)
- W9: T16      (looks at every page, so it comes last)
- W10: T17      (added at the phase's end, owner 2026-12-24)

### T1 · Code: accounts and work are two things
Status: done
Covers: ORG-AC29
Depends on: none
Touches: internal/store, internal/dbconn (new), internal/access (new)
Builder: adapter-builder · strict review

#### Why
On the hosted service a person can belong to many organizations, so accounts can't live in an organization's database. Today both are one piece of code and one file. Design: §2, §3.

#### Rules
- By moving only: the opening of a database, users, sessions, tokens and OAuth leave `store`. An install's file and every answer stay the same.

#### Interfaces
Consumes: nothing
Produces: `internal/dbconn` (opening a database, its queue of writers, the copy a restore makes); `internal/access` (users, passwords, sessions, tokens, OAuth grants), used by `store.Store` in an install's file; a way to open a database of an organization, which holds no accounts (name proposed: `store.OpenWork`)

#### Cases
- ORG-AC29: a self-hosted 1.3.0 install is opened → everyone signs in with the same password, open sessions, tokens and connected apps still work, and it is still one file with no new one beside it (design §1)
- ORG-AC29: what the code offered before and after the move is compared → no function, check or test was lost or changed, only its place (design §5)
- ORG-AC29: phase 1's tests run → all pass, and nothing in them changed but the names of packages (design §5)
- ORG-AC29: an organization's database is made → it has no table for people, sessions, tokens or apps, no "admin" was made in it, and nothing warns of a default password (design §2)
- ORG-AC29: a new self-hosted install starts on an empty folder → its first admin is made as today, with the warning (default)
- ORG-AC29: a self-hosted person uploads a file without any people as a backup → refused as today; that an organization's database has none never loosens this (default)
- ORG-AC29: a person is deleted on a self-hosted install → their sessions, tokens and connected apps end in the same step, as today (default)
- ORG-AC29: the same database is opened for the first time by two at once → both work, and it is made once (default)
- ORG-AC29: a rush of messages is written while someone signs in and a token is used → one queue for the file as today; nothing is refused as "busy" (default)

#### Criteria
- [x] ORG-AC29 (the move changed nothing): `T1-same.go` gives 0 on 55d7509, run again by the lead; phase 1's tests with other names of packages; an install made by the 1.3.0 program opened by the lead

### T2 · Links: a page knows where it lives
Status: done
Covers: ORG-AC10, ORG-AC29
Depends on: none
Touches: templates, static/app.js, internal/handler, internal/mail, internal/auth, internal/flash
Builder: screen-builder

#### Why
Someone with two organizations open in two tabs must never act on the wrong one. So the organization is in the address, and every link has to keep it. Design: §3.

#### Rules
- Every link, form, redirect and email link goes through `Root`. A guard finds any link written without it.

#### Interfaces
Consumes: nothing
Produces: `Base.Root` (string; empty on a self-hosted install, `/o/<org>` on hosted), and the same for links in emails

#### Cases
- ORG-AC29: every self-hosted page, redirect and email is made before and after → the same, byte for byte (design §3)
- ORG-AC10: every page is made with a root, with data that fills each of its parts → each link, form, redirect and address a script calls starts with it (default)
- ORG-AC10: a link, a redirect, a script or an email is written with a bare "/admin" → the guard fails and names the place (default)
- ORG-AC10: "Deleted." is due in one organization, and the next page opened is of another one → it is shown only in its own (default)
- ORG-AC10: after an action the page goes back to where it came from → to the same organization, never to an address the browser or a stranger names (default)
- ORG-AC10: the address of a page holds code, "..", or a second slash in place of an organization → page not found, and nothing of it stands in a link (default)
- ORG-AC10: a form's settings show its example code → the public address as ever, `/f/…`, without the organization (design §3)
- ORG-AC10: with JavaScript off, a period is picked, a message deleted, a chat address tested → the same organization afterwards (default)
- ORG-AC10: `/o/<org>` is opened without the rest → its Overview (default)

#### Criteria
- [x] ORG-AC10 (the links): `root_test.go`, `root_guard_test.go`, `leads_test.go`, `internal/urlsafe`; with two organizations in a browser: T5
- [x] ORG-AC29 (no page of an install changed): `T2-same.go` on 479bdf5 and e1f9d32, run by the lead: 1,477 of 1,489 answers the same; the 12 others are "bulk delete" on a form that is not there, now a 404, and the pages read after it

### T3 · Data: the main database, and the commands for plans
Status: done
Covers: ORG-R10, ORG-AC2, ORG-AC16, ORG-AC17, ORG-AC13, ORG-AC14, ORG-AC29
Depends on: T1, T4
Touches: internal/service (new), internal/cli
Builder: adapter-builder · strict review

#### Why
The service has to know who belongs where, what they may use and how much they have used, without holding a single message. Design: §2.

#### Rules
- The rules that must never break (an owner always, a link once, one account for an email) are kept by the database itself, not only by the page.

#### Interfaces
Consumes: `internal/dbconn`, `internal/access` (T1); `plan.Plan` (T4)
Produces: `service.Main` with accounts, organizations, members, invites, email links, addresses, plans, exceptions and usage; the roles `owner`, `admin`, `member`; the commands `plan list`, `plan set`, `org list`, `org plan`, `org extra`

#### Cases
- ORG-R10: a plan or an exception is changed by command → it holds from the next request (the cases of ORG-AC16, ORG-AC17)
- ORG-AC2: an account is made without a version of the terms → impossible: account, version and time are one write (default)
- ORG-AC2: the terms change later → older accounts keep the version they accepted, and nobody is asked again in this phase (default)
- ORG-AC2: "Ada@x.example" and "ada@x.example" sign up → one account (ORG-AC5)
- ORG-AC13: the last owner is removed, leaves or gets a smaller role → refused, whoever asks (ORG-R8)
- ORG-AC13: two owners leave, or remove each other, at the same moment → one of the two is refused, one owner is left (default)
- ORG-AC13: the program dies while an organization is made → it is there with its owner, or not at all (default)
- ORG-AC14: a person is removed → their tokens and connected apps of this organization end in the same write; those of their other organizations stay (ORG-R9)
- ORG-AC14: that person is invited again later → none of the old tokens works again (default)
- ORG-AC14: an admin is removed or made a member while invites they sent still wait → those invites end, or they could come back by one of their own (default)
- ORG-AC29: the main database is searched after messages, sign-ups and held ones came → no word, sender or IP address of a visitor is in it (owner, 2026-12-22)
- ORG-AC29: it is read by a thief → only hashes of passwords, links, invites and tokens (default)
- ORG-AC29: the main database is missing while organizations' databases are there → the service does not start and says so; it never makes an empty one in its place (design E15)
- ORG-AC29: two organizations choose the same name → both get it, and neither is told of the other (ORG-R6)
- ORG-AC29: a self-hosted install starts → no main database is made (design §1)
- ORG-AC16: a plan's number is changed by command while the service runs → the next page, agent call and message use the new one; no restart (ORG-R10)
- ORG-AC16: one number of a plan is changed → its other numbers and switches stay (default)
- ORG-AC16: a command names an unknown plan or organization, a number below zero or a word → nothing changes, it says which is wrong, and it fails (default)
- ORG-AC16: a new plan is made with a number left out → refused; 0 means none, and nothing means "no limit" by accident (default)
- ORG-AC16: a plan is made smaller → the command says how many organizations are over it now; nothing of theirs is deleted (design E10)
- ORG-AC16: another plan is marked as the first one → new organizations get it, the others keep theirs (ORG-D10)
- ORG-AC16: a new service has no plan yet → sign-up says it is not open yet, and opens with the first plan, without a restart (default)
- ORG-AC17: the reason typed with an exception → shown by the command only, never to the customer (default)
- ORG-AC29: the help is asked for, or a plan command is run, on a self-hosted install → the help names no plan and no organization; the command is unknown as today (ORG-R18)

#### Criteria
- [x] ORG-AC16: `internal/service/plans_test.go`, `internal/cli/hosted_test.go`, `hosted_commands_test.go`; tried in the built program by the lead
- [x] ORG-AC2: `internal/service/accounts_test.go`, `emails_test.go`; its pages: T7
- [x] ORG-AC13 (the rule in the data): `internal/service/members_test.go`, `rules_test.go`, `together_test.go`; two owners at the same moment, 40 times, by the lead
- [x] ORG-AC14 (what ends with a person): `internal/service/members_test.go`, `rules_test.go`

### T4 · Plans: what a plan allows
Status: done
Covers: ORG-AC17
Depends on: none
Touches: internal/plan (new)
Builder: logic-builder · strict review

#### Why
What an organization gets must change without a release, and for one customer alone. Design: §3.

#### Interfaces
Consumes: nothing
Produces: `plan.Plan{Name string; Forms, Users, Messages, HeldDays int; Notices, WaitlistMail, Agents bool}`, `plan.NewException`, `plan.Effective(plan, exception, now)`, which gives `plan.InForce`, `plan.Usage`, `plan.AllLimits`, and the answers, of `InForce` alone and never of the stored plan: may this be made, does this message wait, is a limit near

#### Cases
- ORG-AC17: an exception gives one organization more forms → that number alone comes from the exception, everything else from the plan (ORG-R10)
- ORG-AC17: three organizations share a plan, one gets an exception → the other two are as before (default)
- ORG-AC17: an exception's last day is over → the plan's numbers from the next request on, as for a smaller plan (design E10)
- ORG-AC17: a plan of 3 messages → the third is accepted, the fourth waits; the limit is near from the first message that reaches four fifths (ORG-AC24)
- ORG-AC17: a plan with a number left out → no plan; 0 means none, and nothing means "no limit" by accident (default)
- ORG-AC17: self-hosted → no plan is asked, by a type of its own (`NoLimits`), never by a plan with big numbers (default)

#### Criteria
- [x] ORG-AC17 (the numbers in force): `go test ./internal/plan`, 23 tests; tried by the lead at 9ef027e

### T5 · Service: the front door
Status: done
Covers: ORG-AC9, ORG-AC19, ORG-AC29, ORG-AC30
Depends on: T1, T2, T3
Touches: internal/orgs (new), main.go, hosted.go (new), routes.go, router.go, mcp.go
Builder: adapter-builder · strict review

#### Why
One address serves everyone. Each message, page and agent must reach its own organization, and never another. Design: §3 "The way in", E12.

#### Interfaces
Consumes: `service.Main` (T3), `Base.Root` (T2), the opening of an organization's database (T1)
Produces: `orgs.Use(ctx, id, func(*Org) error)`, `orgs.Each(ctx, func(*Org) error)`; `HOSTED_DIR`; `routes()` made once for each open organization

#### Cases
- ORG-AC9: a signed-in person opens a page of an organization they are not in, and one of an organization that never was → the same "page not found", and the other's database is not even opened, so the time tells nothing (design E1)
- ORG-AC9: the same two addresses without being signed in → both ask to sign in (default)
- ORG-AC9: another organization's form or message is asked for below one's own address → not found, the same as an id that never was (design E1)
- ORG-AC9: Overview lists who is sending too fast → only visitors of this organization's own forms (design E16)
- ORG-AC19: a visitor sends to a form → stored once, in its own organization, and thanked as today (design §3)
- ORG-AC19: a visitor sends to a form that was deleted, or never was → today's "this form is gone" page, without the name of any organization (design §2)
- ORG-AC19: one organization's database can't be opened → its visitor gets a 503 and is never told "ok", its pages say "Something went wrong"; everyone else, and the health check, go on (design E3)
- ORG-AC19: the main database can't be read → a visitor gets a 503, never "ok"; nobody gets in by a rule that could not be read (design E15)
- ORG-AC30: one more organization is asked for than may be open, and all are busy → it is opened all the same and none under way is closed; idle ones close first (design E12, default)
- ORG-AC30: a message arrives in the moment its database is being closed for lack of use → stored and answered (design E12)
- ORG-AC30: the program is told to stop while messages arrive for many organizations → each is stored or refused, never thanked and lost, and it ends in the same 20 seconds (design E13)
- ORG-AC30: an organization's database is from an older version → brought up to date when it is opened; one that fails is named in the log and stops no other (design E14)
- ORG-AC29: `HOSTED_DIR` is not set or empty → as today: no address with an organization, no sign-up page. Set together with `DB_PATH`, or without the terms, the privacy policy or a way to send email → it does not start and names what is wrong (ORG-D9, default)
- ORG-AC29: hosted: the pages Backups and Users of an install are opened by address, by an owner → not there: a copy of the database would hold every waiting message, and one put back would undo the limits (default)

#### Criteria
- [x] ORG-AC9 (the way in)
- [x] ORG-AC19 (stored where it belongs)
- [x] ORG-AC30 (opening and closing)

### T6 · Webhooks: never into the service's own network
Status: done
Covers: ORG-R17, ORG-AC28, ORG-AC29
Depends on: none (its last step waits for the front door)
Touches: internal/webhook, hosted.go (the one line that hands the guard over; Owns: that line)
Builder: adapter-builder · strict review

#### Why
On the hosted service a stranger chooses the address our server calls. It must not be a way to look around inside. Design: §3.

#### Interfaces
Consumes: nothing
Produces: `webhook.Guard`, given to the sender on hosted only

#### Cases
- ORG-R17: an address in the service's own network → not reached, and the error says nothing of it (the cases of ORG-AC28)
- ORG-AC28: an address of each kind (loopback, private, link-local, metadata, "this host", shared provider networks, multicast), old and new style, and an old-style one wrapped in a new-style one → refused, nothing is connected (ORG-R17)
- ORG-AC28: the same address written as one number, in hexadecimal, with leading zeros or shortened → refused (ORG-AC28)
- ORG-AC28: a name has a public and a private address → refused (default)
- ORG-AC28: a name answers public when asked first and private a moment later → what is connected is the address that was checked (design §3)
- ORG-AC28: a public address sends on to a private one, at once or after several steps → refused at that step, and the message is not sent there (design §3)
- ORG-AC28: the address is the service's own public one, a form's address for example → refused, or a form could send to itself without end (default)
- ORG-AC28: the server's environment names a proxy → not used on hosted, or only the proxy's address would be checked (default)
- ORG-AC28: "Test webhook" on a refused address, a closed port, an unknown name, no answer in time, an answer of 404 → one and the same sentence for all; the log says which, without the address (design §3)
- ORG-AC28: the webhook is refused → the message itself is stored, and the visitor thanked as always (default)
- ORG-AC28: a public address, Slack, Discord, and a public one that sends on to another public one → delivered as today (default)
- ORG-AC29: a self-hosted form sends to a program in the home network → delivered as today, and a failure gives today's reasons (ORG-R18)
- ORG-AC28: the hosted program is started and a form there names a private address → refused, so the guard is really handed over (default)

#### Criteria
- [x] ORG-AC28

### T7 · Accounts: sign up, verify, sign in, reset
Status: done
Covers: ORG-R1, ORG-R2, ORG-R3, ORG-R4, ORG-AC1, ORG-AC3, ORG-AC4, ORG-AC5, ORG-AC6, ORG-AC7, ORG-AC29, ORG-AC34
Depends on: T3, T5
Touches: internal/hosted (new), templates
Builder: screen-builder · strict review
Handoff: auth.signup.1-3; auth.verify.1-4; auth.forgot.1-2; auth.reset.1-4; auth.signin.2; settings.account hosted, errors, done (without delete)

#### Why
Whoever has no server needs an account, and must get back into it alone.

#### Interfaces
Consumes: `service.Main` (T3), `internal/access` (T1), the sending of a `letter.Letter`
Produces: signing in on hosted; the emails verify, reset, change of email and "you have an account already" (T14 checks them with the others)

#### Cases
- ORG-R1: an email, a password and the ticked terms → an account, with the version and the time (the cases of ORG-AC1, ORG-AC2, ORG-AC34)
- ORG-R2: the link is not opened yet → the account can't be used (the cases of ORG-AC1, ORG-AC3)
- ORG-R3: a forgotten password → a new one, through a link by email (the cases of ORG-AC4)
- ORG-R4: signing in with the email, and a change of email or password (the cases of ORG-AC5, ORG-AC6)
- ORG-AC2: an email has signs before its "@" that a mail program reads as more than one address, unquoted (a comma, a bracket) → refused as no email address (tests of T3; default)
- ORG-AC10: a notice is due on a page of the service itself, outside every organization → shown there once, and on no organization's page (review of T2: with an empty root its cookie would go to all of them)
- ORG-AC34: QA: auth.signup.1 to 3 → as drawn, but the third no longer says "There is an account with this email": every address gets "Check your email", and the letter to a used one says there is an account already (default)
- ORG-AC1: a password, the right one too, is typed before the link was opened → no page of the app (ORG-R2). In the browser that signed up → "Check your email" with "Send it again". In another → the words of a wrong password and "Just signed up? Open the link in our email first.", as everybody gets them (review of T7)
- ORG-AC34: the same after a sign-up with an address that has an account → the same answers, and each try counts as a wrong one (review of T7)
- ORG-AC34: a post to a page of the service itself, its sign-in or its sign-out comes from another site → refused, and nothing is done. A browser that does not say where it comes from is let through (review of T7)
- ORG-AC1: a stranger signs up with someone's address, then the real person does → the newest sign-up holds: the stranger's password and link are dead. One never verified is gone after its link ends (default)
- ORG-AC34: the link is opened in the browser that signed up → verified. In another browser → it asks for the password first, or a stranger's sign-up would be verified by the one who only clicks (default)
- ORG-AC34: a mail program looks at the link before the person does → it is not used up; only the button on the page uses it. The same for reset, invite and change of email (default)
- ORG-AC3: a link after 24 hours, one used before, and an older one after a newer was sent → auth.verify.4, and nothing changes (screens auth.verify.4)
- ORG-AC4: a link is asked for a known, an unknown and a not verified address → the same page in the same time; the email goes out afterwards. For the not verified one the reset verifies too (default)
- ORG-AC4: a reset link is used in two tabs at once → one password is saved; every device is signed out, and every other open link of that account ends (default)
- ORG-AC5: capitals or blanks around the email → signed in. A wrong password, an unknown email → the same words in the same time (default)
- ORG-AC6: a new email is asked for, with the current password → the old one signs in until the link sent to the new one is opened; then the old address is told, and links sent to it end (ORG-AC6)
- ORG-AC6: the new address belongs to an account already, or gets one before the link is opened → the page says nothing else than always, the old email stays, and nobody else's account is touched (default)
- ORG-AC7: too many tries for one email from many places, or for many emails from one place → slowed down, the same for an email that has no account. Whoever is signed in stays in, and a reset by email still works, so nobody can lock another one out (default)
- ORG-AC7: somebody signs in to an account of their own between tries at another one → nothing is taken off the counts, neither of the email nor of the place (review of T5)
- ORG-AC7: an email can't be sent → the page says so, and "Send it again" works; never "Check your email" for one that was refused at once (default)
- ORG-AC29: self-hosted → user name and password as today; no sign-up, no "Forgot your password?", and their addresses are not there (ORG-R18)
- ORG-AC1: QA: auth.signup.1 and 2 → as drawn; the terms and the privacy policy open from there (ORG-D9)

#### Criteria
- [x] ORG-AC1
- [x] ORG-AC3
- [x] ORG-AC4
- [x] ORG-AC5
- [x] ORG-AC6
- [x] ORG-AC7
- [x] ORG-AC34

### T8 · Roles: what each person may do
Status: done
Covers: ORG-AC12, ORG-AC14, ORG-AC29
Depends on: T5
Touches: internal/handler, internal/mcpserver, templates
Builder: adapter-builder · strict review

#### Why
A colleague who reads messages should not be able to delete them all, on a page or through an agent. Spec: §5a.

#### Rules
- One question, `Can`, asked by every route and tool, from the table in the spec. A route or tool without an answer does not build.

#### Interfaces
Consumes: the member's role from `service.Main` (T3), read at each request
Produces: `Base.Can(action)`; one list of actions, with the roles that may do each; self-hosted: always yes

#### Cases
- ORG-AC12: every line of the table, for each role, on its page and with its tool → exactly as the table says (ORG §5a)
- ORG-AC12: a route or tool is added and nobody said who may use it → the build fails and names it (default)
- ORG-AC12: a member sends what a button they don't see would send → role.no as drawn, and nothing changed; an agent is told that owners and admins could (screens role.no)
- ORG-AC12: a member opens a form's settings by address → refused, and no chat address or notification address is shown: they work like passwords (default)
- ORG-AC12: a member reviews the quarantine → "Not spam" works; Delete, Empty, and "Block this sender" are not offered and are refused; with several picked, only the deleting is refused (ORG §5a)
- ORG-AC12: an admin's agent may delete, then the admin is made a member → its next delete is refused, reading still works; made an admin again, it may delete again (ORG-R9)
- ORG-AC12: an admin tries to make someone an owner, or to change or remove an owner → not offered, and refused (ORG §5a)
- ORG-AC12: the role can't be read → refused, and "Something went wrong"; never allowed by default (default)
- ORG-AC14: someone is removed while a page is open → their next click there gets "page not found", and nothing they sent with it is done; their other organizations are as before (design E2)
- ORG-AC14: their agent asks a moment later, with a token that worked a second ago → refused, and it learns nothing more than with a made-up token (design E2)
- ORG-AC29: self-hosted: everyone who signs in can do everything, and no page names a role (ORG-R18)

#### Criteria
- [x] ORG-AC12
- [x] ORG-AC14

### T9 · Organizations and members
Status: done
Covers: ORG-R5, ORG-R7, ORG-R8, ORG-AC8, ORG-AC10, ORG-AC11, ORG-AC13, ORG-AC14, ORG-AC29, ORG-AC35
Depends on: T7, T8
Touches: internal/hosted, templates
Builder: screen-builder · strict review
Handoff: org.create.1-3; org.switch.1-3; org.settings.1-3 (General only); org.members.1-5; org.invite.1-3; org.accept.1-4

#### Why
A company has more than one person, and a freelancer more than one client.

#### Interfaces
Consumes: `service.Main` (T3), `Base.Can` (T8), signing in (T7)
Produces: the pages of an organization and its members; the email invite (T14 checks it with the others)

#### Cases
- ORG-R5: a person in several organizations → changes between them, and each tab stays in its own (the cases of ORG-AC8, ORG-AC10)
- ORG-R7: an owner or admin invites, changes roles, takes invites back, removes (the cases of ORG-AC8, ORG-AC11; the table of the roles is T8's, ORG-AC12)
- ORG-R8: the last owner → stays one (the cases of ORG-AC13)
- ORG-AC13: the program died between making an organization and making its database → the next time its owner opens it, it is there and empty; no other missing database is ever made anew (tests of T5; default)
- ORG-AC13: an admin invites an address an owner's invite waits for, or takes that invite back → refused, the owner's stays (review of T3)
- ORG-AC8: QA: org.create, org.switch, org.settings for each role → as drawn, without the tabs and the delete of later phases; a person is shown by their email, since nobody is asked for a name (default)
- ORG-AC8: a name of blanks, of 200 letters, with HTML code, with a web address in it → blanks and web addresses are refused, since our emails carry the name; the rest is shown as typed (default)
- ORG-AC35: someone who has an organization on the first plan makes another → refused with the limit box: one on the first plan for each person, or every new one is a new free allowance (default)
- ORG-AC10: two tabs, two organizations, "Empty quarantine" and a settings form sent from the older tab → each acts on its own (design §3)
- ORG-AC10: an old link without an organization → the one used last; no longer a member there → another of theirs; none left → "Name your organization" (design §3, default)
- ORG-AC11: the link after 7 days, used before, taken back, or older than one sent again → "This invite no longer works", and nobody joins (ORG-AC11)
- ORG-AC11: opened by someone signed in with another address → org.accept.3, and nothing is joined; signed out, with an account for that address → sign in and then join, never a new password for that account (default)
- ORG-AC11: "Join" is pressed in two tabs, or the invite is taken back in the same moment → a member once with the invite's role, or not at all (default)
- ORG-AC11: the last free place is taken between the invite and "Join" → the limit box, the invite still waits, and nobody is let in over the limit (default)
- ORG-AC11: hundreds of invites are sent to strangers → slowed for the organization and the person; the letter holds nothing they typed but the organization's name (default)
- ORG-AC13: the last owner wants to leave, or to be made an admin → it says why not, and to make someone else an owner first; with two owners both can (ORG-R8)
- ORG-AC14: someone is removed whose address gets a form's new messages → the address is taken off those forms, and the page names them; else they would read every new message (default)
- ORG-AC29: self-hosted: Users as today; no organization, member or invite in the menu or at an address (ORG-R18)
- ORG-AC35: two are made in two tabs at once; or one is handed to a colleague and a new one made → still one on the first plan for whoever made it (ORG-D11, default)
- ORG-AC35: a member of three organizations of others makes a first one → made: being a member counts for nothing (default)
- ORG-AC12: an admin is refused what only an owner may do → words of its own: neither "You are a member" nor "owners and admins" (review of T8)

#### Criteria
- [x] ORG-AC8
- [x] ORG-AC10
- [x] ORG-AC11
- [x] ORG-AC13
- [x] ORG-AC35

### T10 · Limits: counting, and messages that wait
Status: done
Covers: ORG-R11, ORG-R12, ORG-R14, ORG-AC18, ORG-AC19, ORG-AC21, ORG-AC22, ORG-AC23, ORG-AC29
Depends on: T4, T5
Touches: internal/store, internal/handler (submit, waitlist submit, quarantine), internal/service
Builder: adapter-builder · strict review

#### Why
A plan has a number of messages a month. Nobody's message may be lost over it, and nobody may read more for nothing.

#### Interfaces
Consumes: `plan.Effective`, `plan.Usage` (T4), the usage of `service.Main` (T3)
Produces: `Limits`, the interface `handler` declares, with `NoLimits` for self-hosted; `store.Waiting`, `store.ReleaseWaiting`, `store.DropWaiting`; `waits_until` on messages and sign-ups; the days a held message is kept, given to the store

#### Cases
- ORG-R11: the same limit on a page, for an agent and in the background (the cases of ORG-AC18, ORG-AC19)
- ORG-R12: accepted ones count, held ones when they are released, and deleting gives nothing back (the cases of ORG-AC19, ORG-AC22; after a kill it is T13's, ORG-AC27)
- ORG-R14: held messages → read up to the allowance, kept for the plan's days (the cases of ORG-AC21, ORG-AC23)
- ORG-AC19: the last message of the month and the next one → both visitors get the same answer; the first is in the inbox, the second waits (design E6)
- ORG-AC19: every way out is asked for a waiting message (inbox, next and previous, Overview, search, export, each tool, email, chat notice, its own address) → no word, name, email or IP address of it anywhere; the form's page says how many wait (design E7)
- ORG-AC19: its id is known, and it is marked as spam, read, deleted or released, on a page or by an agent → not found, and it goes on waiting: else "spam" would be the way to read it (default)
- ORG-AC19: two messages arrive for the last place, ten for two places → exactly as many as fit are accepted, the others wait (design E5)
- ORG-AC19: a waitlist sign-up over the limit → the visitor gets their position; the person is in no list, export or waitlist email, and gets the confirmation when they are let in (ORG-D3)
- ORG-AC19: accepted messages are deleted, or marked as spam by hand → the month's count stays; back from the quarantine they are not counted a second time (ORG-R12, default)
- ORG-AC19: the program dies, or the main database fails, after the message was saved → the message stays, the visitor is thanked, and it is counted later (design E4)
- ORG-AC21: a rule sends everything to spam → the first ones of the month, as many as the plan has messages, can be read; deleting those opens no others (ORG-R14)
- ORG-AC21: a held one above the allowance, on a page, by a tool, in an export → its score, and the reasons with their points; hidden: text, sender, IP address, and the matched words, which are pieces of the text (design E8)
- ORG-AC21: "Not spam" on it, or on 40 picked at once, with 3 places left → the 3 oldest go to the inbox and are counted; the others wait for a month, and the page says so (design E8)
- ORG-AC22: a wave of spam far over the allowance → the month's count does not move, the next real message is accepted, all spam is stored (ORG-D2)
- ORG-AC23: a held message, counted from when it was held → there on the 14th day, gone after it (owner, 2026-12-22)
- ORG-AC18: the last free form is made on two pages, or on a page and by an agent, at once → one is made, the other is told which limit; forms over a smaller plan go on taking messages (design E10)
- ORG-AC29: self-hosted: any number of messages, forms and people; nothing ever waits or is hidden, held ones stay 30 days, and an upgraded database gained only what design §2 names, all of it empty (design §2)
- ORG-AC23: the plan gets fewer days for held messages → those held already keep the days they had, only new ones get fewer (design E10)

#### Criteria
- [x] ORG-AC18 (the refusal)
- [x] ORG-AC19
- [x] ORG-AC21
- [x] ORG-AC22
- [x] ORG-AC23 (held messages; the round that deletes them on the service is T13's)

### T11 · Agents: one organization each
Status: done
Covers: ORG-R9, ORG-AC15, ORG-AC26, ORG-AC29
Depends on: T8
Touches: internal/handler (tokens, oauth), internal/mcpserver, mcp.go
Builder: adapter-builder · strict review
Handoff: settings.approve.4; settings.tokens.5

#### Why
An agent that works for one client must not see another one's messages.

#### Interfaces
Consumes: `Base.Can` (T8), `plan.Effective` (T4), tokens and grants with their organization (T3)
Produces: a token and a grant name one organization; `/mcp` finds it by the token

#### Cases
- ORG-R9: a token or an app → one organization, no more than its person may, and it ends with them (the cases of ORG-AC15; who leaves is T8's, ORG-AC14)
- ORG-AC15: QA: settings.approve with the choice → as drawn; only the person's own organizations stand there, also with a single one (screens settings.approve.4)
- ORG-AC15: the answer sent names an organization the person is not in, or forms of another one than picked → nothing is granted, and it is not said whether it exists (default)
- ORG-AC15: the person is removed between "Allow" and the app fetching its access → no access (design E2)
- ORG-AC15: one app is connected to a first and then to a second organization → both connections stay, each sees its own (default)
- ORG-AC15: an agent asks for an id of the person's other organization → not found, the same as an id that never was (design E1)
- ORG-AC15: a member connects an app that wants to delete → deleting is not offered, and refused if it is sent all the same (ORG-R9)
- ORG-AC15: an owner opens API tokens → everyone's, with whose each is, and can end any; an admin can end members' ones; a member sees their own (ORG §5a)
- ORG-AC15: someone registers apps by the hundred, or makes many tokens at once → nobody else's app, half connected, or token, just made and not yet seen, is lost by it (default)
- ORG-AC26: a plan without agents: a token, a connected app, a new connection → each refused with the reason; settings.tokens says it, and tokens can still be ended there (ORG-R16)
- ORG-AC26: the plan loses agents and gets them back → the same tokens and apps work again; trying in between ended none of them (default)
- ORG-AC26: messages wait or are above the spam allowance → an agent gets the numbers and why, never a word of them (design E7, E8)
- ORG-AC29: self-hosted: the approval page has no choice of an organization, and tokens and tools are as today (ORG-R18)
- ORG-AC15: an app is approved for an organization → asks the action of one's own tokens there, by the role of now (review of T8)
- ORG-AC12: a message was marked by a colleague's agent → a member reads that an agent of that colleague did it, and not the name of the token (review of T8, default)
- ORG-AC15: something breaks inside one call of a tool → that call is answered with an error, as a page answers 500, and every other organization goes on; the same for each kind of work in the background (test author of T10, default)

#### Criteria
- [x] ORG-AC15
- [x] ORG-AC26

### T12 · Plan and limits: what people see
Status: done
Covers: ORG-R15, ORG-AC17, ORG-AC18, ORG-AC20, ORG-AC29
Depends on: T9, T10
Touches: internal/hosted, templates
Builder: screen-builder
Handoff: plan.usage.1-4; limit.reached.1-2; limit.waiting.1-3; forms.list.6

#### Why
Whoever meets a limit should know at once which one, what still works, and whom to ask.

#### Interfaces
Consumes: `Limits`, `store.Waiting` (T10), `plan.Usage` (T4), members and owners (T9)
Produces: the limit box, one part of a page used everywhere

#### Cases
- ORG-R15: at a limit → which one it is, and who can change it (the cases of ORG-AC17, ORG-AC18)
- ORG-AC17: QA: plan.usage.1 to 4 → as drawn, with "Ask us for more" and the contact address in place of "See plans" and "Upgrade" (ORG-D6)
- ORG-AC17: a plan or an exception changes while the page is open → the next look shows the new numbers; another organization's page does not change (ORG-R10)
- ORG-AC17: more is in use than the plan now has → "6 of 5", never a number below zero, and what is there keeps working (design E10)
- ORG-AC17: messages wait from last month, and this month is nearly empty → both numbers with their month, and that a new month does not free the old ones (ORG-D4)
- ORG-AC17: the usage can't be read → a dash and the warning, never 0 (default)
- ORG-AC18: QA: each limit, seen by an owner, an admin and a member → which one, what still works; an admin and a member are told who can change it, with several owners all of them (screens limit.reached.2)
- ORG-AC18: the last free form goes to a colleague while someone fills in a new one → the limit box, and everything typed is still there (default)
- ORG-AC18: invites that wait count as people → the last place can't be promised twice; one taken back is free again (default)
- ORG-AC20: QA: limit.waiting.1 to 3 → numbers and dates, no name and no text; from seven days before the end it says how many go and when (design E11)
- ORG-AC20: messages were let in → the sentence says how many, and speaks of emails only if emails go out in this plan (default)
- ORG-AC20: only waitlist sign-ups wait → the same box on the waitlist's page (default)
- ORG-AC18: a member opens the plan's page by address → refused; the count of waiting messages on a form they do see (ORG §5a, default)
- ORG-AC29: self-hosted: no Plan in the menu, no limit box on any page (ORG-R18)

#### Criteria
- [x] ORG-AC17
- [x] ORG-AC18
- [x] ORG-AC20 (the pages)

### T13 · In the background: nightly round, sending, backup
Status: done
Covers: ORG-R13, ORG-R19, ORG-AC20, ORG-AC23, ORG-AC27, ORG-AC29, ORG-AC31
Depends on: T10
Touches: internal/orgs, internal/broadcaster, internal/cli, main.go
Builder: adapter-builder · strict review

#### Why
What nobody clicks must happen too: old messages go, waiting ones come in, counts are put right, and there is a copy of everything.

#### Interfaces
Consumes: `orgs.Each` (T5), `store.ReleaseWaiting`, `store.DropWaiting` (T10)
Produces: the nightly round; the release after more room; one sender of waitlist emails for each open organization; `backup create` for the whole service, and the command `org restore`, which puts one organization back

#### Cases
- ORG-R13: what comes over the limit → waits a month, and more room brings it in with its notices (the cases of ORG-AC20, ORG-AC23; the emails are T14's, ORG-AC24)
- ORG-R19: one organization is put back from the copy of the whole service → the others stay as they were (the cases of ORG-AC31)
- ORG-AC30: a waitlist email is due to be tried again in an organization that nobody has opened → it is opened for it and the email goes out, and only the ones with something to send are opened (tests of T5; default)
- ORG-AC20: the program died between letting a message or a sign-up in and sending what it missed → the next round sends it, once; a sign-up's confirmation too (tests of T10; default)
- ORG-AC27: one that began to wait last month is let in this month → it counts in the month it began to wait, by the limit that holds now, and that month's tally is copied again (tests of T10; default)
- ORG-AC19: the program died between keeping a form's address and making the form → the nightly round takes the address back, and it no longer counts toward the limit; a form being made in that moment keeps its own (review of T3)
- ORG-AC20: the plan gets bigger, but not for all that wait → the oldest go in up to the new number, forms and waitlists together; the others go on waiting (design E9)
- ORG-AC20: new messages arrive while waiting ones go in → together never more than the limit (default)
- ORG-AC20: the program dies halfway, or two rounds run at once → it goes on after the start; no message is lost or let in twice, no notice sent twice (ORG-AC20)
- ORG-AC20: the notices of messages let in → to the addresses the form has now, slowly one after the other; none by email if the plan has no emails (ORG-R16, default)
- ORG-AC20: a message is let in at the moment its month ends → in the inbox, not deleted (default)
- ORG-AC23: a message waits since January 31 → kept to the last day of February; one of December 20 to January 20. Off for a week → deleted at the next round, never a day early (design E11, default)
- ORG-AC23: nobody opened an organization for months → the round reaches it: old ones go, its database is brought up to date; one that fails is named and stops no other (design E14)
- ORG-AC27: the program is killed at each step between a message, its count, a release and a limit email, and some messages are deleted meanwhile → the counts are right next morning: neither lower for what was deleted nor short of what was not counted (design E4)
- ORG-AC27: the program is started anew every evening → the round still happens, at the start if it is due (default)
- ORG-AC31: a backup is made while messages arrive and a new form is made → every organization's copy is whole, and no form in it is without its address (default)
- ORG-AC31: one organization is put back → its messages, forms and rules are those of the copy; its members, plan and counts, and every other organization, are as now; a visitor meanwhile is stored or refused (ORG-R19)
- ORG-AC31: the copy put back is an old one, or another organization's → old: waiting ones still wait, ended tokens stay ended, waitlist emails are not sent again. Another's: refused (default)
- ORG-AC20: one organization writes to thousands of people → another's waitlist email goes out in the same minutes; after a restart only those with something to send are opened (design §3)
- ORG-AC29: self-hosted: `backup create` makes the same one file as today, and the daily clean-up and the digest are as before (ORG-R18)
- ORG-AC20: a message of a form with a chat address alone is given back, marked as spam and given back again → the chat is told once: what was sent is noted for each way of sending, not for emails alone (review of T10)
- ORG-AC19: the last copy of a month was missed → the nightly round copies last month's tally too (review of T10)

#### Criteria
- [x] ORG-AC20 (letting in)
- [x] ORG-AC23
- [x] ORG-AC27
- [x] ORG-AC31

### T14 · Emails: account, invites, limits
Status: done
Covers: ORG-R16, ORG-AC24, ORG-AC25, ORG-AC29, ORG-AC32
Depends on: T9, T10
Touches: internal/letter, internal/hosted, internal/handler
Builder: adapter-builder · strict review
Handoff: email.account verify, reset, invite, near, over; waitlist.write.4

#### Why
An owner who does not look at the app must hear that messages wait before the first one is deleted.

#### Interfaces
Consumes: `plan.Usage` and "is a limit near" (T4), the owners (T3), which limit emails went out (T3)
Produces: the emails near and over; what a plan without emails sends and says

#### Cases
- ORG-R16: a plan without emails → none for messages and to waitlists, and those about the account go out (the cases of ORG-AC25; agents are T11's, ORG-AC26)
- ORG-AC24: the count reaches four fifths, then the first message waits → one email each to every owner, none to admins and members (ORG-AC24)
- ORG-AC24: a tiny plan, where one message does both → only the one that messages wait (default)
- ORG-AC24: ten messages cross the limit at once, or the program restarts just then → one email to each owner (default)
- ORG-AC24: the plan gets bigger in the middle of the month, and that limit is reached too → told again, once for each limit: else nobody hears that messages wait (default)
- ORG-AC24: the email can't be sent → tried again by the nightly round, and only then counted as sent (default)
- ORG-AC24: a new month begins while old ones still wait → no email for that alone (default)
- ORG-AC25: a plan without emails: a new message, one after "Not spam", one let in, a waitlist's confirmation, an email to a waitlist → none is sent; Slack, Discord and webhook notices go out; verify, reset, invite and limit emails too (ORG-R16)
- ORG-AC25: a form's settings and the page to write to a waitlist on such a plan → both say so before anything is typed; an address set earlier is kept and used again with a bigger plan (default)
- ORG-AC25: emails to waitlists are switched off while one is being sent → it stops, says how many got it, and goes on when they are back (default)
- ORG-AC32: QA: the five emails in light and dark, and as plain text → as drawn, but "Ask us for more" in place of "See plans", and nothing about tags (ORG-D6)
- ORG-AC32: an organization's name holds HTML code, a line break, or a sentence like "your account is closed" → shown as a name in quotes, never as a link, a heading or a part of the head (default)
- ORG-AC32: the emails near and over → numbers and the first date something goes; no name, address or word of a message (design E7)
- ORG-AC29: self-hosted: none of these emails; new messages, confirmations and the digest as today. Hosted: no digest (ORG-D7)

#### Criteria
- [x] ORG-AC24
- [x] ORG-AC25
- [x] ORG-AC32

### T15 · Proof: two organizations never meet
Status: done
Covers: ORG-R6, ORG-AC9, ORG-AC10, ORG-AC12, ORG-AC29, ORG-AC30
Depends on: T1 to T14
Touches: tests only
Builder: none (tests), strict review

#### Why
One customer who sees another's message is the worst that can happen here. So it is tried on everything there is, taken from the program itself. Design: §5.

#### Interfaces
Consumes: the route table and the tool list of the running program
Produces: nothing

#### Cases
- ORG-R6: anybody of another organization, or their agent → "not found", and nothing is changed or told (the cases of ORG-AC9, ORG-AC10)
- ORG-AC9: every route and every tool, with a person of one organization and the real ids of another → the answer is the same as for ids that never were: status, words, headers; and the other's database and the main one did not change (design E1)
- ORG-AC9: the other's id stands in the address, in a sent field, in a list of picked ones between own ids → the own ones are done, and the count told names no other (default)
- ORG-AC9: a route or tool is added later → it is in this test by itself, or the test fails (design §5)
- ORG-AC9: both organizations have the same sender, words and form name → search, export, Overview, quarantine and the agent of one show only its own (default)
- ORG-AC9: everything sent by itself (emails, chat notices, waitlist emails, limit emails) → holds only its own organization's words and links (default)
- ORG-AC9: one organization's database is broken, closed or put back while the other is used → the other's pages never show its name, a path or an error of it (design E3)
- ORG-AC9: a person of both organizations uses a token of the first → the second is not found, though its pages open for them (ORG-R9)
- ORG-AC10: every action that changes or deletes, from two tabs in turn → each hits the organization in its address (design §3)
- ORG-AC12: every route and tool, for each role and for someone removed a second ago → the table of the spec; removed: not found (design E2)
- ORG-AC30: 3,000 organizations with random requests, traffic on 200 at once, more than may be open → every message thanked for is stored once in its own; memory and open files under the numbers of the design (design E12)
- ORG-AC30: the same with a stop and a start in the middle → nothing thanked for is missing (design E13)
- ORG-AC29: self-hosted: the same list of routes → no address with an organization, no sign-up, no plan (ORG-R18)
- ORG-AC30: a round goes through 3,000 organizations while visitors write, on a slow disk too → the files that are open stay under the number of the design, with those that are just being closed; if not, an opening waits once too many are closing (tests of T5, E12)

#### Criteria
- [x] ORG-AC9
- [x] ORG-AC10
- [x] ORG-AC12
- [x] ORG-AC30

### T16 · Every new page at every width, by keyboard and without a script
Status: done
Covers: ORG-R18, ORG-AC29, ORG-AC33
Depends on: T15
Touches: templates, static/app.css, docs, e2e/support/pages.ts
Builder: screen-builder
Handoff: every state named in T7, T9, T11, T12

#### Why
Many people meet these pages first on a phone, from an email. And nobody who runs their own server should read about plans.

#### Interfaces
Consumes: `e2e/support/pages.ts` (phase 1)
Produces: nothing

#### Cases
- ORG-R18: a self-hosted install → as before, and nothing of all this in it (the cases of ORG-AC29)
- ORG-AC33: every new page and state at 320, 390, 768 and 1280, light and dark, with an organization's name and an email of 60 letters → no sideways scroll, every button in reach (ORG-AC33)
- ORG-AC33: a new page or state is not in the list of pages → the test fails and names it (default)
- ORG-AC33: with JavaScript off: sign up, change the organization, invite, change a role, remove, ask for more → each works, and what can't be undone still asks first (default)
- ORG-AC33: by keyboard alone: the organization menu and the question before removing → opened, left and closed, and the focus comes back where it was (default)
- ORG-AC33: an error at a field, a limit box, "Sent again" → read out by a screen reader, and never told by colour alone (default)
- ORG-AC33: a password manager on sign-up, sign-in and reset → knows which field is the email, the old and the new password (default)
- ORG-AC29: all self-hosted pages, emails, tools, the help and the guides are searched → no organization, member, plan or upgrade, but for places on a list with a reason (ORG-R18)
- ORG-AC29: all hosted pages, emails and tool texts are searched → no "on this instance", "self-hosted", data file, server log or setting's name; the days in the quarantine are the plan's, not 30 (default)
- ORG-AC29: a 1.3.0 install is upgraded once more, at the end → everything of phase 1's upgrade test holds; its database gained only what design §2 names, all of it empty
- ORG-AC29: all tests of phase 1 on a self-hosted build → pass unchanged (design §5)

#### Criteria
- [x] ORG-AC29
- [x] ORG-AC33

### T17 · Emails about new messages: a stranger says yes first
Status: ready
Covers: ORG-R20, ORG-AC36, ORG-AC29
Depends on: T14, T16
Touches: internal/service, internal/hosted, internal/handler, templates, e2e/support/pages.ts
Builder: adapter-builder · strict review
Handoff: form.notify.waits, confirm.link.notify, confirm.link.notify.done, email.new.notify

#### Why
Somebody can type any address into a form's settings, a stranger's too, and then have our server write there as often as the form is sent. Design: E17.

#### Interfaces
Consumes: the links of an email (T7), who is in an organization (T3), the emails of a plan (T14), how many emails one address gets by strangers
Produces: whether an address may get an organization's messages

#### Cases
- ORG-AC36: an owner's, admin's or member's own address, in other capitals or with a name around it → emails at once, no link (ORG-R20)
- ORG-R20: any other address, on a new form or a changed one → saved, one email with a link there, and the page says that it waits (ORG-AC36)
- ORG-AC36: a message, one after "Not spam" and one let in, before the yes → in the inbox, no email, and none later for it; chat and webhook go out (default)
- ORG-AC36: the link is opened by a program that checks emails → nothing happens before the button; no account is needed (ORG-D13)
- ORG-AC36: the yes → the next message goes there, from every form of this organization that names it, and from no other organization's (ORG-R20)
- ORG-AC36: the link twice, after 7 days, or an older one after a newer → said as for other links, and nothing changes (design E17)
- ORG-AC36: saved ten times, "Send the link again" ten times, and by many organizations → one address gets no more than the day's number, and the page never says that one was sent that wasn't (design E17)
- ORG-AC36: somebody who is only invited → a stranger until the invite is accepted (default)
- ORG-AC36: a person changes their email → their forms go on writing, without a new yes (default)
- ORG-AC36: a person leaves or is removed → off the forms as today; put back on one, their address is a stranger's, also when it had said yes before (ORG-D15)
- ORG-AC36: the form is saved again without a change, or its address goes and comes back after a yes → no second question (default)
- ORG-AC36: a plan without emails → no link is sent and the page says what it says today; with a bigger plan the page offers the link (ORG-AC25)
- ORG-AC36: the main database can't be read when a message is to be sent → no email to a stranger, and none lost to somebody who said yes (design E15)
- ORG-AC36: an organization is put back from a copy → its forms name what they named, a yes counts as it is now, and no link goes out (ORG-AC31)
- ORG-AC36: a copy of the service → holds the yes, and no link that works (ORG-R19)
- ORG-AC36: an organization's name holds HTML code, a line break or a sentence → in quotes, in the email and on the page (default)
- ORG-AC36: a member and an agent → neither the address nor that it waits (ORG-AC12)
- ORG-AC36: the new states at 320, 390, 768 and 1280, light and dark, by keyboard and without a script → as every page (ORG-AC33)
- ORG-AC29: an install → an address counts at once, as before; no page, email or table of this

#### Criteria
- [ ] ORG-AC36
