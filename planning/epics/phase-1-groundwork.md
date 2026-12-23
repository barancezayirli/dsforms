# Phase 1 — Groundwork
Status: Approved (owner, 2026-12-21)
Spec: specs/groundwork.md · Design: designs/phase-1-groundwork.md · Handoff: design/brief.md, design/screens.md and the pictures in design/batch-1, 3, 4 and 5
Done when: a copy of dsforms 1.3.0 with messages in it is upgraded with the guide, and opens as Formward in the new look, with everything still there.

## Background
The product gets its new name and look before anything new is built on it. The tests get fast first, because every later task pays for slow ones. Then the code is cut into clear pieces and the shared parts are made, so that no screen is styled on its own.

## Waves
- W1: T1 ∥ T2      (nothing shared)
- W2: T3      (touches almost every file, so it runs alone)
- W3: T4 ∥ T5      (T4 owns the store and the forms and messages handlers; T5 owns templates, static and the page list)
- W4: T6 ∥ T7      (T6 owns main.go; T7 touches no Go start-up code)
- W5: T8 ∥ T9      (nothing shared)
- W6: T10 ∥ T11      (T10 owns the mail side; T11 owns the quarantine page)
- W7: T12 ∥ T13      (nothing shared)
- W8: T14 ∥ T15      (T14 owns the public form handler; T15 adds tests elsewhere)
- W9: T17      (the same handlers as T14, after it)
- W10: T15      (tests elsewhere, after the fixes it tests)
- W11: T18      (after the first part of T15, in the same package)
- W12: T16      (looks at every page, so it comes last)

### T1 · Tests: a full run takes about a minute
Status: done
Covers: T1-AC1, T1-AC2, T1-AC3
Depends on: none
Touches: internal/store, .claude/workflow.conf (T1 also makes the one test steady that depends on how busy the computer is)
Builder: adapter-builder

#### Why
Every task waits for the tests, and on GitHub they take about 17 minutes. Almost all of that is password hashing at full strength inside tests. Design: §3, §8.

#### Interfaces
Consumes: nothing
Produces: nothing; `passwordCost() int` stays private to the store

#### Cases
- T1-AC1: the Go test job runs on GitHub from its first step to its last, race check on, no saved results reused → it ends in under 5 minutes (default)
- T1-AC1: the tests that ran before the change and after it are compared → none was removed, skipped or marked slow to save time (default)
- T1-AC1: a test not marked slow takes longer than the limit in a task's checks → the checks fail and name it (default)
- T1-AC2: the program is built as a release is and started on an empty folder → the first admin's password is stored at strength 12 (design §5)
- T1-AC2: in that same program a user is added and a password is changed, on the page and by command → each is stored at strength 12 (default)
- T1-AC2: the program starts with made-up settings that ask for a weaker password strength → still 12 (default)
- T1-AC3: a password stored at strength 12 by version 1.3.0 is typed at sign-in → the person is signed in, and the stored password is not rewritten (default)
- T1-AC3: a wrong password is typed for that same user → refused, as today (default)
- T1-AC3: a stored password shorter than today's minimum of 12 characters is typed → it still signs in, as today (default)

#### Criteria
- [x] T1-AC1 The Go test job on GitHub finishes in under 5 minutes, with the race check on, in the run of the task's last commit. (GitHub run 50953031931: the Go job took 2 min 31 s, its tests 84 s)
- [x] T1-AC2 The real program stores a new or changed password at strength 12, and there is no setting that lowers it. (`password_strength_test.go`; also seen in the built program)
- [x] T1-AC3 A password stored before the change still signs in. (`internal/handler/auth_test.go`)

### T2 · Tests: a page is checked in a real browser
Status: done
Covers: T2-AC1, T2-AC2, T2-AC3
Depends on: none
Touches: e2e (new), Makefile, .github/workflows/test.yml, .gitignore, .claude/workflow.conf (the e2e_all line; Owns: that line, T1 owns slow_limit)
Builder: screen-builder

#### Why
Nothing today notices a page that is broken only in a browser: a script error, a wrong colour, a page wider than a phone.

#### Interfaces
Consumes: nothing
Produces: `make e2e`, `make e2e-changed BASE=<ref>`; `e2e/support/pages.ts` with one list of every page and its states; the helpers `signIn`, `seed`, `expectNoSidewaysScroll`, `expectAccessible`

#### Cases
- T2-AC1: the one command runs on a clean checkout → it builds the program, starts it on a new empty folder, runs the tests, stops it and removes the folder (default)
- T2-AC1: another copy of the app is already running on this computer → it keeps running, and the tests never talk to it (default)
- T2-AC1: the person's shell has settings for a real data file and a real mail server → the tests use neither (default)
- T2-AC1: one browser test fails → the command ends as failed, and the program it started is stopped (default)
- T2-AC1: the build fails, or the program stops while starting → the command fails with the program's own message, and no test runs against an older build (default)
- T2-AC1: two checkouts run the command at the same time → both finish, each on its own program and data (default)
- T2-AC1: a change touches only the list of pages or a shared browser helper → the short run still runs every browser test (default)
- T2-AC2: a commit is pushed to a branch the workflow covers → the Go tests and the browser tests run as two jobs side by side (design §3)
- T2-AC2: one of the two jobs fails → the run is failed, and the other job still finishes and shows its own result (default)
- T2-AC3: a page's script throws an error, or writes an error to the console → that page's test fails and shows the page and the error (default)
- T2-AC3: a style, script, font or picture of a page is missing → that page's test fails and names the file (default)
- T2-AC3: the page under test is itself an error page → its own "not found" or "server error" answer does not fail the test; a missing file on it does (default)
- T2-AC3: a request is dropped because the person moved to another page → the test does not fail (default)
- T2-AC3: a page is added to the list and its test asks for no error check → it is watched all the same (default)

#### Criteria
- [x] T2-AC1 One command builds the program, starts it on an empty temporary folder, runs the browser tests, and stops only what it started. (`e2e/start.spec.ts`, `command.spec.ts`, `helpers.spec.ts`)
- [x] T2-AC2 The browser tests run on GitHub beside the Go tests, on every pull request and every push to `main`, the release branch and a phase branch. (`e2e/workflow.spec.ts`; GitHub run 50953031931: both jobs side by side, passed)
- [x] T2-AC3 An error in the browser's console, or a file that fails to load, fails the test of that page. Left out: the page's own answer when an error page is tested, and a request dropped by moving on. (`e2e/pages.spec.ts`, `watch.spec.ts`)

### T3 · Name: dsforms is called Formward
Status: done
Covers: GRD-R1, GRD-R2, GRD-AC1, GRD-AC2, GRD-D6, GRD-D7
Depends on: T1, T2
Touches: every package (imports), go.mod, templates, static, docs, README.md, Makefile, Dockerfile, .github
Builder: adapter-builder

#### Why
The product has a new name, and a person should never wonder which of the two they are using. It waits for T1 and T2 because it changes every file, and they prove it broke nothing.

#### Rules
- Two commits: first the module path alone, which a script can repeat; then the words.
- The list of places that keep the old name is one list, in the test, with a reason for each. An entry that a later task removes names that task: the data file, commands and guides' commands (T6), the image (T12), the cookies and the menu's setting (T5).
- The server's short name for programs is "formward"; its title is "Formward".

#### Interfaces
Consumes: `make e2e` (T2)
Produces: module path `github.com/barancezayirli/formward`; `store.APITokenPrefix = "fwd_"`, `store.RefreshTokenPrefix = "fwr_"`

#### Cases
- GRD-R1: a new submission, the daily quarantine summary, and a Slack and a Discord notification are sent → each says Formward and none says the old name (default)
- GRD-R1: a command is run with a wrong word or with no arguments → its help says Formward and uses the new command name (default)
- GRD-R1: a form is called "dsforms feedback", and the sender address set by the owner contains the old name → both are shown and sent as typed (default)
- GRD-R1: a plain JSON notification is sent to someone's own program → its fields are the same as before the change (default)
- GRD-R2: an install with no data path set has only the old data file, and this task alone is merged → that file is still opened (design E2)
- GRD-R2: the change log and the old design notes are read → they keep the old name (default)
- GRD-AC1: every page is shown with data that fills each of its parts → the old name appears nowhere, page titles and error pages included (default)
- GRD-AC1: the old name is put back in one place that is not on the kept list, in capitals, mixed case, or with a space or hyphen → the search fails and names the place (default)
- GRD-AC1: a new page, guide or setting example that contains the old name is added → the search finds it without being told about the file (default)
- GRD-AC1: a place on the kept list no longer contains the old name → the search fails until the entry is removed (default)
- GRD-AC1: an entry on the kept list has no reason → the search fails (default)
- GRD-AC1: the public website page is opened → it says Formward, and its texts and sections are otherwise as before (default)
- GRD-AC2: an agent connects → the server's name, title, description and instructions say Formward (default)
- GRD-AC2: the agent lists its tools → the tool names are the same as before, and no tool's text has the old name (default)
- GRD-AC2: the agent reads the instructions → the warning that submissions are written by strangers is still there, unchanged (default)
- GRD-AC2: a program calls without a valid token, or asks how to sign in → it is refused as today, and the answer says Formward (default)
- GRD-D6: a token is made on the page and by command → both start with the new prefix (default)
- GRD-D6: a token with the old prefix, stored before the change, is used → it works with the same rights and the same end date (owner, 2026-12-21)
- GRD-D6: an old token that was revoked or has expired is used → refused (default)
- GRD-D6: an old token is sent with only its prefix changed to the new one → refused (default)
- GRD-D6: an app connected before the change renews its access → it gets it, and the new tokens have the new prefixes (owner, 2026-12-21)
- GRD-D7: a submission arrives in the form "Contact" → the subject is "[Formward] New submission: Contact" (default)
- GRD-D7: the form's name contains the old name → only the part in brackets says Formward; the form's name is as typed (default)

#### Criteria
- [x] GRD-AC1 (`internal/oldname`, `internal/handler/name_test.go`, `name_test.go`)
- [x] GRD-AC2 (`internal/mcpserver/mcpserver_test.go`, `oauth_routes_test.go`, `internal/handler/name_test.go`; also seen in the built program)

### T4 · Code: one file per subject
Status: done
Covers: T4-AC1, T4-AC2
Depends on: T3
Touches: internal/store, internal/handler/admin.go, .claude/workflow.conf
Builder: adapter-builder

#### Why
Two files hold most of the product, and the next phase would make them larger. Design: §3a.

#### Rules
- Code moves and nothing else changes: no renamed function, no new one.

#### Interfaces
Consumes: nothing
Produces: the files named in design §3a

#### Cases
- T4-AC1: the functions, types, constants and their comments are listed before and after the move → the two lists are the same; only the file differs (default)
- T4-AC1: the tests from before the move run on the moved code → all pass, and no test file was edited (default)
- T4-AC1: a moved file is changed in a later task → it gets the same strict review as the file it came from (default)
- T4-AC2: a file of the store or the handlers has 750 lines → accepted; 751 → the check fails and names the file and its length (default)
- T4-AC2: a test file has more than 750 lines → accepted (default)

#### Criteria
- [x] T4-AC1 Every function, type, constant and comment is the same as before the move, only its file differs, and every test passes unchanged. (`T4-same.go`: 625 pieces, 0 differ; no test file edited)
- [x] T4-AC2 No file in the store or the handlers, tests aside, is longer than 750 lines. (`layout_test.go`)

### T5 · Look: shared parts, the menu, and signing in
Status: done
Covers: GRD-R10, GRD-R15, GRD-AC16, GRD-AC17, GRD-AC25, GRD-AC29, GRD-AC30, GRD-AC39, GRD-D5, T5-AC1, T5-AC2
Depends on: T3
Touches: static/app.css, static/app.js, templates/parts.html (new), templates/base.html, the bare pages, internal/handler/page.go, internal/handler/auth.go, internal/handler/templatefuncs.go, internal/auth, internal/flash, main.go (page list), AGENTS.md
Builder: screen-builder
Handoff: shell.nav.1-5, 8-11; auth.signin.1, 3-6; error.pages.1, 3; public.thanks (plain); design §3a

#### Why
Every other screen is built from these parts. Made once here, no screen needs its own styling.

#### Rules
- Pages that a later task restyles may look unfinished until then, but every one of them works.

#### Interfaces
Consumes: `make e2e`, `e2e/support/pages.ts` (T2)
Produces: `templates/parts.html` with `page-head`, `notice`, `empty`, `field`, `person`, `number`, `code`, `pager`, `question`, `bare-start`, `bare-end`; `Base.NotFound(w, r)`; the classes `card`, `list`, `side-panel`, `stack`, `cluster`, `split`; `handler.Pages`; the test that guards the parts, with a list of pages not yet moved that only gets shorter

#### Cases
- GRD-R10: each page of today is opened once the shared parts are in place → it opens with all the content it had (default)
- GRD-R10: a person who had collapsed the menu before the upgrade opens the app → the menu is still collapsed (design §3)
- GRD-R10: a page is loaded into the side panel, or part of it can't be loaded → as in the shared rows (design E9, E10)
- GRD-R15: every link on every page is followed → none ends on "page not found" (default)
- GRD-R15: every page is searched for tags, "What happened next", plans, organizations, agent skills, "Forgot your password?" and "Create an account" → none of them is there (default)
- GRD-AC16: QA: shell.nav.1 to 5 and 8 to 11, light and dark, at 1280 and 390 → each shows what the brief says for that state (screens shell.nav.1)
- GRD-AC16: the user name is 60 letters without a space, on a phone and beside a narrow menu → it is cut short and "Log out" stays in reach (default)
- GRD-AC16: nothing is unread and nothing is held → the menu shows no number at Forms or Quarantine (screens shell.nav.5)
- GRD-AC16: a notice is shown and then another page is opened → the notice is gone (default)
- GRD-AC16: the default password is changed → the warning about it is gone from every page (screens shell.nav.8)
- GRD-AC17: QA: auth.signin.1 and 3 to 6 → each shows what the brief says for that state (screens auth.signin.1)
- GRD-AC17: a wrong password for a real user, and any password for a user who doesn't exist → both get the same "Invalid username or password." (screens auth.signin.3)
- GRD-AC17: five wrong tries, then the right password → a page in the new look says to wait 15 minutes, and nobody is signed in (screens auth.signin.4)
- GRD-AC17: the right password, 15 minutes after the fifth wrong try → signed in (screens auth.signin.4)
- GRD-AC17: one wrong password, then the right one, on the way to approving an app → the app's request opens (screens auth.signin.6)
- GRD-AC17: the sign-in address asks to go on to another website → after signing in, the app's own list of forms opens (default)
- GRD-AC25: QA: error.pages.1 and 3 → each says what happened and has a way back (screens error.pages.1)
- GRD-AC25: an address that doesn't exist, with HTML code in it → the "page not found" page, showing nothing of that address (default)
- GRD-AC25: any page, or a piece for the side panel, breaks while it is being made → the "something went wrong" page, without the technical reason (default)
- GRD-AC29: a visitor lands on the built-in thank-you page → it says the message came through, and the name Formward is nowhere on it, tab title included (GRD-D9)
- GRD-AC30: every page, those without a menu too, on a device set to dark and on one set to light → dark on the first, light on the second (owner, 2026-12-21)
- GRD-AC30: the device switches to dark while a page is open, with JavaScript off → the page turns dark without a reload (default)
- GRD-AC39: any user opens the menu → Home, Forms, Waitlists, Quarantine, Filter rules, Users, API tokens and Backups, in that order, and nothing else (GRD-AC39)
- GRD-AC39: agents are switched off on the server → "API tokens" is still in the menu (default)
- GRD-D5: a browser signed in before the upgrade opens a message → it is asked to sign in, and then that message opens (default)
- GRD-D5: that browser signs in and then signs out → the next page asks to sign in, and the old cookies are gone (lead, 2026-12-21)
- T5-AC1: a page gets a fixed inline style, a colour of its own, or a class the stylesheet doesn't have → the test fails and names the page and the thing (design §3a)
- T5-AC1: the stylesheet has a class that no page and no script uses → the test fails and names it (design §3a)
- T5-AC1: a page has only a worked-out width in a style, and an example to copy that contains a style → the test passes (design §3a)
- T5-AC1: a page on the list of pages not yet moved already follows the rules → the test fails until it is taken off the list (default)
- T5-AC2: the shared parts are listed → exactly those of design §3a, each written once (owner, 2026-12-21)
- T5-AC2: a part is given a name and a text with HTML code in them → both show as typed (default)
- GRD-R13: with JavaScript off, on a phone, the menu is opened → every place in it can be reached (default)

#### Criteria
- [x] GRD-AC16: visit_test.go, e2e/look.spec.ts
- [x] GRD-AC17: internal/handler/auth_test.go; tried on the built program
- [x] GRD-AC25: visit_test.go, internal/handler/page_test.go
- [x] GRD-AC29: visit_test.go, internal/handler/name_test.go
- [x] GRD-AC30: e2e/look.spec.ts (242 passed)
- [x] GRD-AC39: visit_test.go
- [x] T5-AC1 A page that uses a fixed inline style, a colour of its own, or a class that is not in the stylesheet fails a test. (look_test.go, 6 gates at 17db995)
- [x] T5-AC2 The parts are the ones in design §3a, a task that adds one names it, and each is written once. (look_test.go, question_test.go, e2e/question.spec.ts)

### T6 · Upgrade: the data is found, and the old commands work
Status: done
Covers: GRD-R5, GRD-R6, GRD-AC7, GRD-AC8, GRD-AC9, GRD-AC10, GRD-AC11, GRD-AC12, GRD-D4, GRD-D12, GRD-D13
Depends on: T3
Touches: main.go, internal/cli (new), internal/config, internal/backup, Dockerfile, docker-compose.yml, docker-compose.dev.yml, AGENTS.md
Builder: adapter-builder

#### Why
An app that looks for its data under a new name starts empty, and to its owner that looks like everything is lost.

#### Interfaces
Consumes: nothing
Produces: `config.ResolveDBPath() (config.DataFile, error)`, `store.Open(path)` for an existing file only; `cli.Run(args []string, out, errOut io.Writer) int`

#### Cases
- GRD-R5: every mix of old file, old parked copy, new file and new parked copy, no path set → the app uses a file that has data or refuses; it never creates one beside another (design E2, E3, E4, E6)
- GRD-R5: a path is set and other data files lie beside it → the set path is used and the others are not touched (design E1)
- GRD-R5: the path setting is present but empty → it counts as not set, as today (default)
- GRD-R5: the data folder can't be read → the reason is shown, nothing starts, no file is created (design E5)
- GRD-R5: an existing install takes our new example settings → it still opens its old data (default)
- GRD-R6: the user, token and backup commands under the old name, with the arguments of 1.3.0 → same result, same exit code (default)
- GRD-R6: a container whose own start command is the old program name → the server starts (default)
- GRD-R6: a mistyped command under the old name or the new → an error and a failing exit code; no server starts (default)
- GRD-R6: a command run without the secret key set → it works, as today (default)
- GRD-R6: a backup made by command → its file name starts as in 1.3.0 (default)
- GRD-AC7: only the old data file is there → its messages are shown, and no file under the new name appears (design E2)
- GRD-AC7: the old version was stopped with its last messages still in the log file beside the data file → those messages are there too (default)
- GRD-AC8: an empty data folder → a data file under the new name, and none under the old (design E3)
- GRD-AC8: the same install is restarted → the same file is used, with what was added in between (design E3)
- GRD-AC9: both files are there → the server does not start, the message names both files and the setting, and neither file is changed (design E4)
- GRD-AC9: a parked old copy and a new data file, no path set → refuses and names both (design E4)
- GRD-AC9: the person then sets the path to either one → the app starts with that one (design E1)
- GRD-AC10: the chosen data file is missing and its parked copy is there, path set or not, old name or new → the server refuses, names the parked copy, and creates, moves or removes nothing (design E6)
- GRD-AC10: the parked copy is then moved back → the app starts with all its data (default)
- GRD-AC10: the old version stopped after the restored file was in place, before the parked copy was removed → the app starts with the restored data and leaves the parked copy alone (design E2)
- GRD-AC10: unfinished uploads of the old and the new version lie in the folder of an app that starts → they are removed; backups and parked copies beside them are not (design §3)
- GRD-AC11: the backup line of the 1.3.0 guide, word for word, with our new Compose file → exit code 0, and a backup in the chosen folder that opens and holds the messages (default)
- GRD-AC11: the same while visitors are sending messages → the backup opens, and holds every message stored before it began (default)
- GRD-AC11: no backup folder is set, or it can't be written to → an error, a failing exit code, and no word of success (default)
- GRD-AC12: no path set, old file only: a user added by command → that user can sign in on the server (design E2)
- GRD-AC12: no path set, a new install: a token made by command → the server accepts it (design E3)
- GRD-AC12: both files are there, or the data file is missing and its parked copy is there → each command refuses with the server's message and a failing exit code, and changes nothing (design E4, E6)
- GRD-D4: an upgraded install takes messages, restarts and restores a backup → its data file still has the old name, and no second one appears (default)
- GRD-D4: the backups page of an upgraded install → it names the file really in use (default)
- GRD-D12: our new Compose file → the same service and volume names as before (default)
- GRD-D13: a script that looks for backups by the old start of their name → finds the new ones (default)
- GRD-R5: commands run while a backup is being restored → after each restore that says it succeeded, all restored data is there (T6's review)
- GRD-AC11: the disk is full while a backup is written → a failing exit code, and no file that looks like a backup (T6's review)

#### Criteria
- [x] GRD-AC7: datafile_test.go; T6-docker.sh on a real 1.3.0
- [x] GRD-AC8: datafile_test.go; T6-docker.sh
- [x] GRD-AC9: datafile_test.go, internal/config/dbpath_ways_test.go; T6-docker.sh
- [x] GRD-AC10: datafile_test.go, internal/config/advice_test.go, internal/backup/killed_test.go; T6-docker.sh
- [x] GRD-AC11: commands_test.go, internal/cli/cli_test.go; T6-docker.sh
- [x] GRD-AC12: datafile_test.go (the built program and every command)

### T7 · Look: Overview, the forms, and a form's settings
Status: done
Covers: GRD-R16, GRD-AC18, GRD-AC19, GRD-AC26, GRD-AC40, GRD-D22
Depends on: T5
Touches: templates (home, dashboard, form_new, form_edit), internal/handler/overview.go, chart.go and forms.go, internal/store/aggregates.go, static/app.css, static/app.js (T6 does not touch these)
Builder: screen-builder
Handoff: home.overview.1-8; forms.list.1-5; forms.edit (only the parts that exist today)

#### Why
Overview is the first page a person sees, and three of its four small charts draw the same line.

#### Interfaces
Consumes: the shared parts and `handler.Pages` (T5)
Produces: nothing

#### Cases
- GRD-R16: accepted, unread, held and signups are four different amounts → each number shows its own (default)
- GRD-R16: the period changes from 7 to 90 days → Submissions and Spam held change with it, Unread and Waitlist don't (screens home.overview.5)
- GRD-R16: a message was held just before the first day of the period, and one just after it began → Spam held equals what the chart shows as held (default)
- GRD-R16: the address asks for a period of "abc" or 9999 days → 30 days are shown and marked as picked (default)
- GRD-AC18: QA: home.overview.1 to 8 → each shows what the brief says for that state (screens home.overview.1)
- GRD-AC18: some numbers can't be read → those show as unknown, never as 0, with the warning (screens home.overview.7, design E9)
- GRD-AC18: there is no form and no waitlist yet → three steps: create a form, put it on your site, send a test (screens home.overview.3)
- GRD-AC18: the list of forms can't be read → the warning, and not the steps of the first day (default)
- GRD-AC18: the newest message has HTML code in its name and text → both show as typed (default)
- GRD-AC19: QA: forms.list.1 to 5 → each shows what the brief says for that state (screens forms.list.1)
- GRD-AC19: a form has a name of 200 letters and notifies nobody → the card keeps its width, says nobody is notified, and its buttons are in reach (screens forms.list.5)
- GRD-AC19: two forms, one busy and one quiet → each card's small chart shows its own form (default)
- GRD-AC26: QA: create a form, its settings, the example code, an error, delete → the new look, with every part of today (default)
- GRD-AC26: a form is created with only a name → it exists, and its settings open with its address and the example code (default)
- GRD-AC26: a form is created with a landing page that isn't a web address → nothing is created, the reason is shown, and everything typed is still there (default)
- GRD-AC26: settings are saved with an error, after another strictness was picked → nothing is saved, and the new strictness is still picked (default)
- GRD-AC26: a form made before the upgrade is opened and saved unchanged → all its settings are the same (owner, 2026-12-21)
- GRD-AC26: delete is pressed and then cancelled → the form and its messages are still there (screens form.settings, delete confirm)
- GRD-AC26: a form has no landing page → its example code has the trap field and no landing page (default)
- GRD-AC40: Overview has data → one chart, accepted beside held per day, and no small chart beside the four numbers (design §3)
- GRD-AC40: the history can't be read → no empty chart is drawn, and the page says it could not be loaded (design E9)
- GRD-D22: the number of unread messages can't be read → a dash on Overview and on the form's card, no number in the menu, and the warning (default)
- GRD-AC26: a signed-in person opens the settings of a form that was deleted → the "page not found" page, not a line of bare text (default)
- GRD-AC26: settings are saved → "Saved." is shown once (screens form.settings)
- GRD-R13: with JavaScript off, another period is picked on Overview, and a chat address is tested in a form's settings → both work, with the result on a page (default)
- GRD-AC26: a form that is gone is opened, edited or deleted, and the database fails while a page is made → "Page not found" or "Something went wrong" in the look, with a way back; never bare text (T5's decisions)
- GRD-AC26: a form's settings on a phone 390 wide → the three strictness choices stay in one shape and can each be tapped; the link to the quarantine looks like a link without its colour; the address and the example code can be scrolled with the keyboard (T5's screen check)
- GRD-AC26: settings are saved while the database fails → "Your changes were not saved. Try again.", and what was typed is still there (screens shell.nav.10)
- GRD-AC19: Overview and the forms on a phone → every link and button is at least 44 px to tap (T5's screen check)
- GRD-AC18: Overview on a phone, signed in as a user whose name has 60 letters → the greeting wraps, and the page is no wider (T5's test check)

#### Criteria
- [x] GRD-AC18: overview_test.go, e2e/forms.spec.ts; pictures in planning/qa/phase-1/T7
- [x] GRD-AC19: forms_test.go, internal/store/form_order_test.go, e2e/forms.spec.ts
- [x] GRD-AC26: settings_test.go, paste_test.go, chat_address_test.go, e2e/forms.spec.ts, e2e/question.spec.ts (294 passed); tried on the built program
- [x] GRD-AC40: overview_test.go, chart_width_test.go

### T8 · Upgrade: a real 1.3.0 install keeps everything
Status: done
Covers: GRD-R3, GRD-R4, GRD-R8, GRD-AC3, GRD-AC4, GRD-AC5, GRD-AC6, GRD-AC14, GRD-D3
Depends on: T6
Touches: testdata/upgrade (new), .gitignore, a new test file at the root, internal/backup
Builder: adapter-builder

#### Why
The promise to people who already run dsforms is that nothing is lost. It is kept by a test, not by care.

#### Interfaces
Consumes: `config.ResolveDBPath`, `cli.Run` (T6)
Produces: `testdata/upgrade/v1.3.0.db` and `v1.1.0.db`, and the script that made them

#### Cases
- GRD-R3: the full settings of a 1.3.0 install, unchanged → the app starts and asks for no new setting (owner, 2026-12-21)
- GRD-R3: a person who had an account → signs in with the same user name and password (owner, 2026-12-21)
- GRD-R3: a waitlist email was only partly sent when the old version stopped → those not yet marked as sent get it, and those marked as sent do not (default)
- GRD-R3: a database of 1.1.0, the newest version published as an image → opens with the same counts (default)
- GRD-R3: the app is started a second time on the upgraded data → nothing is doubled or lost (default)
- GRD-R4: a signup to a waitlist address made in 1.3.0 → it is stored in that waitlist (owner, 2026-12-21)
- GRD-R4: a token revoked, or an app disconnected, before the upgrade → still refused (default)
- GRD-R8: a backup made by the old backup command → restored, with its messages (default)
- GRD-R8: a file that is no database, or a database of another program → refused, and the data in use is unchanged (default)
- GRD-AC3: a filled 1.3.0 database → the same number of forms, submissions, held messages, waitlist signups, users and filter rules (owner, 2026-12-21)
- GRD-AC3: each form's settings → the same name, addresses, redirect, chat address and format, and spam level as before (owner, 2026-12-21)
- GRD-AC3: read and unread marks, and each held message's reasons, score and date of holding → the same as before (default)
- GRD-AC3: a sender blocked in 1.3.0 writes again → held, by the same rule (default)
- GRD-AC3: a message held for more than 30 days → deleted at the start, as 1.3.0 did; one held for 29 days stays, and its count does not begin again (default)
- GRD-AC4: a browser post to an old form address → stored in that form, and the visitor is sent where that form says (owner, 2026-12-21)
- GRD-AC4: a JSON post to an old form address → stored, and answered as 1.3.0 answered (default)
- GRD-AC4: a post with hostile field names and values to an old address → stored and shown as plain text (default)
- GRD-AC5: an old token that may read → reads the messages from before and after the upgrade (owner, 2026-12-21)
- GRD-AC5: an old token limited to one form, or to reading → still refused outside that (default)
- GRD-AC5: an old token whose time has run out → refused (default)
- GRD-AC6: an old connection renews → a new access that works, with the same rights and forms, and nobody is asked (owner, 2026-12-21)
- GRD-AC6: the same old renewal key is used a second time → refused, and the connection ends, as today (default)
- GRD-AC6: the renewal comes from a different app → refused, and the right app can still renew (default)
- GRD-AC14: a backup downloaded from 1.3.0 is restored in a new install → its forms, messages and users are there (default)
- GRD-AC14: after that restore → everyone signs in again, and tokens and connected apps must be made again, as today (default)
- GRD-AC14: the replacement can't be put in place → the data from before is back in use, and the page says so (default)
- GRD-D3: one run on the 1.3.0 data: start, sign in, post, read with the token, renew the app → all work with no step in between (owner, 2026-12-21)

#### Criteria
- [x] GRD-AC3: upgrade_test.go, upgrade_data_test.go, on data made by 1.3.0 and 1.1.0
- [x] GRD-AC4: upgrade_use_test.go, on data made by 1.3.0 and 1.1.0
- [x] GRD-AC5: upgrade_use_test.go, on data made by 1.3.0 and 1.1.0
- [x] GRD-AC6: upgrade_use_test.go, on data made by 1.3.0 and 1.1.0
- [x] GRD-AC14: upgrade_restore_test.go, on data made by 1.3.0 and 1.1.0

### T9 · Look: a form's inbox, a message, and search
Status: done
Covers: GRD-R12, GRD-AC20, GRD-AC21, GRD-AC22, GRD-AC34, GRD-AC49, GRD-D23, GRD-D24
Depends on: T5
Touches: templates (form_detail, submission_detail, search, parts), internal/handler/submissions.go and search.go, static/app.css, static/app.js
Builder: screen-builder
Handoff: forms.inbox.1-6, 8, 9, 11, 12; forms.message.1-10, 15; search.results.1-4

#### Why
Reading messages is what people open the app for, every day.

#### Interfaces
Consumes: the shared parts (T5)
Produces: the part `message-fields` in `templates/parts.html`, given a list of `handler.Field`, the message and `hiddenBlocks`

#### Cases
- GRD-R12: an unread message in the list, seen without colour → the word "new" tells it apart (default)
- GRD-R12: a screen reader reaches a row's tick box and its delete button → each says whose message it is (default)
- GRD-AC20: QA: forms.inbox.1 to 6, 8, 9, 11 and 12, without tags and actions → each shows what the brief says for that state (screens forms.inbox.1)
- GRD-AC20: a message has only rating, visit date and "would recommend" → its row shows those fields and their values (screens forms.inbox.8)
- GRD-AC20: page 3 of 4,812 messages at 25 a page → messages 51 to 75, with "3 of 193" (screens forms.inbox.12)
- GRD-AC20: a saved address asks for page 999 of 4 → page 4 (default)
- GRD-AC20: all on this page are picked and deleted → these 25 are gone, and those on other pages are still there (screens forms.inbox.5)
- GRD-AC20: two are picked, and one was already deleted in another window → the other is deleted, without an error (default)
- GRD-AC21: QA: forms.message.1 to 10 and 15, without tags and actions → each shows what the brief says for that state (screens forms.message.1)
- GRD-AC21: a message has text and four other fields → the fields, then the text (picture message-light)
- GRD-AC21: a message has no email → no "Reply", and it says why (screens forms.message.3)
- GRD-AC21: a message has HTML code and a web address in it → both show as text, and the address can't be clicked (default)
- GRD-AC21: a field is called "Spam check passed" → it is shown among what the person sent, not as our words (default)
- GRD-AC21: a message of 64 KB without a space → it wraps, and the page is no wider (default)
- GRD-AC21: a message that was held and given back → its reasons and score are still shown (screens forms.message.8)
- GRD-AC21: the reasons can't be read → it says so, and doesn't say the check was passed (screens forms.message.9)
- GRD-AC21: a message from before scores were kept → "score not recorded", not 0 (default)
- GRD-AC21: a message is opened by its address, with JavaScript off → a page with the same content as the side panel (screens forms.message.5)
- GRD-AC21: a message with hidden instructions → the lines are pointed out, and the message is shown exactly as sent (screens forms.message.10)
- GRD-AC21: a held message is opened by its inbox address → it opens in the quarantine and stays unread (default)
- GRD-AC21: a message already deleted in another window is deleted here → "page not found", and nothing else is deleted (default)
- GRD-AC22: QA: search.results.1 to 4 → each shows what the brief says for that state (screens search.results.1)
- GRD-AC22: a word is in one accepted and one held message → only the accepted one, with the name of its form (screens search.results.2)
- GRD-AC22: quotes, a percent sign and HTML code are searched for → the page opens and shows the search as typed (default)
- GRD-AC22: more than 50 messages match → 50 are shown, and it says there are more (default)
- GRD-AC34: a message is opened with Enter and closed with Escape → the focus is back on its row (default)
- GRD-AC34: Tab is pressed past the last button of an open message → the focus stays in the message, and can be seen (default)
- GRD-AC34: "Older" is pressed three times with the keyboard → the focus is on "Older" each time (default)
- GRD-AC34: a message is answered, then deleted, with the keyboard alone → each works, and the delete asks first
- GRD-AC49: a message is deleted, from its panel or with others → one line says how many were deleted (default)
- GRD-D23: a message whose name field is called "Full Name", "NAME" or "name" → the list, the message, search and Overview all show the same name (default)
- GRD-D24: 50 messages match, then 51 → no hint, then "There are more. Add a word to narrow it down." (default)
- GRD-R13: with JavaScript off, two messages are picked and deleted, and 50 rows a page are chosen → both work (default)
- GRD-AC21: a message or form that is gone is opened, and the database fails while a page is made → "Page not found" or "Something went wrong" in the look, with a way back; never bare text (T5's decisions)
- GRD-AC20: the inbox on a phone → names, "review them" and the choice of rows are at least 44 px to tap; between 641 and 900 px wide the list doesn't scroll sideways (T5's screen check)
- GRD-AC22: search is opened without words on a phone → the hint is a whole sentence, without a missing key (T5's screen check)

#### Criteria
- [x] GRD-AC20: inbox_test.go, listed_test.go, inbox_size_test.go, e2e/messages.spec.ts; pictures forms.inbox.*
- [x] GRD-AC21: message_test.go, e2e/messages.spec.ts; pictures forms.message.*
- [x] GRD-AC22: search_page_test.go, internal/store, internal/mcpserver/searchwords_test.go; pictures search.results.*
- [x] GRD-AC34: e2e/messages.spec.ts, e2e/order.spec.ts
- [x] GRD-AC49: inbox_test.go, internal/store/deleted_test.go

### T10 · Look: the emails
Status: done
Covers: GRD-R14, GRD-AC36, GRD-AC37, GRD-AC38, GRD-D9, GRD-D10, GRD-D14, GRD-D15, GRD-D16, GRD-D17, GRD-R21, GRD-AC47, T10-AC1
Depends on: T3
Touches: internal/letter (new), internal/mail, internal/handler/digest.go, internal/handler/waitlist_submit.go, internal/broadcaster, internal/store (one query for the broadcast), main.go (interface checks), AGENTS.md, .claude/workflow.conf (`letter` in `sensitive=`: it puts what visitors typed into emails)
Builder: adapter-builder
Handoff: email.message (few, many, long); email.digest (few, many); email.waitlist (confirmation, broadcast)

#### Why
For many owners the email is the product: they see it more often than the app. Today it is plain text with its fields in a random order.

#### Interfaces
Consumes: nothing
Produces: `letter.Render(l letter.Letter) (text, html string, err error)`; `(*mail.Mailer).SendLetter(to, subject string, l letter.Letter) error`

#### Cases
- GRD-R14: each kind of email the app sends today (new message, daily list of held messages, waitlist confirmation, broadcast) → one email with a styled and a plain text version (default)
- GRD-R14: email sending is not set up → no email goes out, and messages, held messages and signups are kept as today (default)
- GRD-AC36: QA: email.message few, many and long, email.digest few and many, email.waitlist confirmation and broadcast, in light and dark, at 1280 and 390 → they match the pictures, without "Leave the list" and "Made with Formward" (screens email.message, email.digest, email.waitlist)
- GRD-AC36: a message with a name and a text → the title is "<name> wrote to you", the form is named under it, and the name is not repeated in the fields (screens email.message few)
- GRD-AC36: a message without a name or without a text → the title is "A new message in <form>" (screens email.message many)
- GRD-AC36: 10 fields, then 11 → all 10 with no extra line, then the first 10 and "And 1 more field. Open the message to see all of them." (screens email.message many)
- GRD-AC36: the same message sent twice → its fields are in the same order both times: name, email, then A to Z (default)
- GRD-AC36: a text of 1,000 characters, then one of 1,001 → the first is whole, the second ends at a whole word with "The message goes on. Open it to read all of it." (screens email.message long)
- GRD-AC36: "Read and answer" is pressed → that message opens, after signing in if needed (screens email.message)
- GRD-AC36: 128 messages are held → the email says 128 are waiting, lists the 50 newest and says "And 78 more" (screens email.digest many)
- GRD-AC36: the reasons of one held message can't be read → its row says "reason unavailable" and the email still goes out with the others (default)
- GRD-AC36: a broadcast was half sent when the app was upgraded → the rest get it in the new look, and nobody marked as sent gets it again (default)
- GRD-AC37: a message with 24 fields and a long text → the plain text has the same title, form, fields, cut text and "more" lines as the styled version (default)
- GRD-AC37: an email with a button → the plain text shows the button's full address (default)
- GRD-AC37: a text with empty lines, accents and emoji → the plain text keeps every line break and character (default)
- GRD-AC38: field names and values with formatting, a picture and a link in their code → design E8, in the new-message email (design E8)
- GRD-AC38: a waitlist signup whose name holds a link in its code → the confirmation shows the characters as typed (design E8)
- GRD-AC38: a held message whose sender name holds formatting → the daily list shows the characters as typed (design E8)
- GRD-AC38: a held message with only a text, no name and no address → the daily list calls it "Submission" and never shows the text (default)
- GRD-AC38: a waitlist owner's own text contains a web address → it can be clicked, while an address a visitor typed into their name can't (default)
- GRD-D9: a confirmation and a broadcast are sent → neither version says "Formward" anywhere (default)
- GRD-D10: a confirmation and a broadcast are sent → the waitlist's name is at the top, shown as text (default)
- GRD-D10: the waitlist's name can't be read while a broadcast is going out → that email counts as a failed try and is tried again up to today's limit, never sent without a name (default)
- T10-AC1: line breaks in a form's name, a notification address, a signup's name used in the subject, and the sender setting → design E7, in all four emails (design E7)
- T10-AC1: "Yılmaz & Söhne" as form name, waitlist name and sender name → it reads right in the subject and the sender, and the sender's address still works (design E7)
- T10-AC1: a message whose name field looks like a subject → the subject holds only "[Formward] New submission:" and the form's name (default)
- T10-AC1: typed text that looks like the start of another part of an email → it stays text, and the email still has exactly two versions (default)
- T10-AC1: one unbroken line of 64 KB → the email is sent and can be read, with no line longer than email allows (default)
- GRD-D14: a message with the field names "Name", "EMAIL" and "budget" → the order is name, email, budget (default)
- GRD-D15: any new message → the time and the IP address are on one quiet line, in both versions (default)
- GRD-D16: nothing is held → no daily email goes out, as today (default)
- GRD-D17: an address in the owner's text and one in a visitor's name, in the same line → only the owner's is a link (default)
- GRD-R21: "{{name}}", "{{email}}" and "{{position}}" in the subject and the text → filled in for each person, in both versions (default)
- GRD-R21: a person signed up without a name → the place is empty, as in the confirmation, and never shows "{{name}}" (default)
- GRD-R21: a visitor whose name is "{{email}}" → it is shown as typed and not filled in (default)
- GRD-AC47: two people with different names → each email holds its own name and position (default)

#### Criteria
- [x] GRD-AC36: email_test.go, internal/mail/new_message_test.go, internal/handler/digest_test.go, internal/handler/confirmation_test.go, internal/broadcaster/broadcast_email_test.go, upgrade_test.go, e2e/email.spec.ts; pictures in planning/qa/phase-1/T10
- [x] GRD-AC37: internal/letter/letter_test.go, internal/mail/new_message_test.go
- [x] GRD-AC38: internal/letter/letter_test.go, internal/mail/new_message_test.go, internal/handler/digest_test.go, internal/broadcaster/broadcast_email_test.go
- [x] GRD-AC47: internal/broadcaster/broadcast_email_test.go, internal/store/recipient_test.go
- [x] T10-AC1 Nothing a person typed can add or change a header of an email, in any of the emails, and names with accents read right: internal/mail/headers_test.go, internal/mail/only_here_test.go

### T11 · Quarantine: read what a held message says
Status: done
Covers: GRD-R18, GRD-R19, GRD-AC23, GRD-AC24, GRD-AC43, GRD-AC44, GRD-AC45, GRD-D2, GRD-D8, GRD-R20, GRD-AC46, GRD-AC48, GRD-D18, GRD-D19
Depends on: T9
Touches: templates (quarantine, rules), internal/handler/quarantine.go, static/app.css, static/app.js
Builder: screen-builder
Handoff: spam.quarantine.1-9, 11-14; spam.rules.1-7

#### Why
A person has to decide whether a held message is spam without being shown what it says. On a phone, opening one seems to do nothing.

#### Interfaces
Consumes: the part `message-fields` (T9)
Produces: nothing

#### Cases
- GRD-R18: a held message is opened → what the person wrote and the reasons it was held are in the same panel (owner, 2026-12-21)
- GRD-R18: a message on the second page of the quarantine is opened → that message is shown, not the first one of the first page (default)
- GRD-R18: the address of a held message that was since released or deleted → no message is open, and the page says this one is no longer held (default)
- GRD-R19: at 1280, with the list scrolled to its last row, that row is opened → the opened message is in view and has the focus (default)
- GRD-R19: at 390 without JavaScript, a held message is tapped → the page opens at that message (default)
- GRD-AC23: QA: spam.quarantine 1 to 9 and 11 to 14 in light and dark, at 1280 and 390 → they match the pictures, and the brief where there is no picture (screens spam.quarantine.1-9, 11-14)
- GRD-AC23: "Not spam" pressed twice → one email goes out, and the second press says it is already in the inbox (default)
- GRD-AC23: "Empty quarantine" with 128 held → the question names 128, and "Cancel" deletes nothing (screens spam.quarantine.8)
- GRD-AC24: QA: spam.rules 1 to 7 in light and dark, at 1280 and 390 → they match the pictures, and the brief where there is no picture (screens spam.rules.1-7)
- GRD-AC24: a wrong address range is added → nothing is saved, and the page says what is wrong with it (screens spam.rules.4)
- GRD-AC24: a rule that already exists is added again, from the quarantine or from the rules → there is still one, and the page says it already exists (default)
- GRD-AC43: a message with a text, a name, an email and 24 more fields → every field with its name, then the text (screens forms.message.4)
- GRD-AC43: a message with only odd fields and no text → every field is shown, with no empty message box (screens forms.message.3)
- GRD-AC43: field names and values that contain formatting or a script → they are shown as the characters typed, and nothing runs (default)
- GRD-AC43: the reasons can't be read → what the person wrote is still shown, with a note that the reasons can't be read (screens spam.quarantine.12)
- GRD-AC43: a held message, then the same one after "Not spam" → the same fields in the same order in both places (default)
- GRD-AC44: a held message with text meant for an agent → the same notice as on an accepted one, with the lines, above an unchanged message (default)
- GRD-AC44: such text in a field's name → the notice says it was in a field's name (default)
- GRD-AC44: an ordinary held message → no such notice (default)
- GRD-AC45: at 390, the last of 25 held messages is tapped → its panel is at the top of the view and has the focus (screens spam.quarantine.13)
- GRD-AC45: at 390, "Back to the list" is pressed → the row just opened is in view again (screens spam.quarantine.13)
- GRD-AC45: at 390, the panel can't be loaded → the message opens as a normal page (default)
- GRD-D2: a held message is opened from the list and by its own address → both show what the person wrote (owner, 2026-12-21)
- GRD-D8: each button of an opened held message, and of the bar for picked rows → it has the new words and does what it did before (default)
- GRD-D8: a held message without an email, and one without an IP address → the buttons that need the missing one are not there (default)
- GRD-D18: "Not spam" is pressed → the message is unread in its form, and the page says so and that the notification is on its way (default)
- GRD-D18: email sending is not set up → the page says only that the message is back in its form (default)
- GRD-R20: "Not spam", "Delete" and each block button, on a message opened from the second page → that message is acted on, and the list stays on that page (default)
- GRD-AC46: 60 messages are held, and the 40th is opened and released → the 40th is in its form, and the first is still held (default)
- GRD-D19: with JavaScript off, "Delete" is pressed → it is deleted at once, as today (default)
- GRD-AC23: with JavaScript off, two held messages are picked → they can be deleted or released together (default)
- GRD-AC48: a held message is opened, read and released with the keyboard alone → it is in its form, and the focus is on the next one in the list (default)
- GRD-AC23: a held message that is gone is opened or acted on, and the database fails while the page is made → "Page not found" or "Something went wrong" in the look, with a way back; never bare text (T5's decisions)
- GRD-AC23: the quarantine and the filter rules are read by a screen reader → each page has one main heading, and every column of a list has a name (T7's screen check)

#### Criteria
- [x] GRD-AC23: quarantine_*_test.go, e2e/quarantine.spec.ts; pictures spam.quarantine.* in planning/qa/phase-1/T11 (state 10 is not built, GRD-D18)
- [x] GRD-AC24: rules_page_test.go, internal/screen/rules_health_test.go, e2e/quarantine.spec.ts; pictures spam.rules.*
- [x] GRD-AC43: quarantine_page_test.go, e2e/quarantine.spec.ts
- [x] GRD-AC44: quarantine_page_test.go
- [x] GRD-AC45: e2e/quarantine.spec.ts
- [x] GRD-AC46: quarantine_page_test.go, quarantine_actions_test.go
- [x] GRD-AC48: e2e/quarantine.spec.ts, every_address_test.go

### T12 · Upgrade: both image names, and the guide
Status: done
Covers: GRD-R7, GRD-R9, GRD-AC13, GRD-AC15, GRD-D11
Depends on: T6
Touches: .github/workflows/docker-publish.yml, docs, README.md, .claude/skills/release
Builder: adapter-builder

#### Why
Someone who upgrades reads one page and knows what to do, what looks different, and how to go back.

#### Interfaces
Consumes: the behaviour of T6
Produces: `docs/upgrading.md`

#### Cases
- GRD-R7: the names a release writes → each version, its short form and "latest" exist under the new image name and under the old (default)
- GRD-R7: the names after the repository is renamed → still both, since neither is taken from the repository's name (design §8)
- GRD-R7: the registry refuses one of the two names → the release run fails and shows it (default)
- GRD-AC13: the release workflow → builds once and names that image under both names (default)
- GRD-AC13: QA: after the release, both names at one version → the same fingerprint (default)
- GRD-R9: the guide on what changes → it names signing in once more, the new subjects of both emails (a new message and the daily summary), the new file name of a backup downloaded from the page, the new token start, the new button words, the kept data file name and both image names (GRD-D4 to GRD-D8, GRD-D11)
- GRD-R9: the guide on data → make a copy first, and keep the volume, the folder and the path setting as they are (default)
- GRD-R9: QA: the guide's way back, followed on an upgraded install → the earlier version opens the same data, with the messages received since (design §1)
- GRD-R9: every version, command and image name in the guide → it exists (default)
- GRD-R9: the guide or operations.md on a proxy on the same computer → it says which host name to pass on, so that `/mcp` doesn't answer 403, as in 1.3.0 too (T8, lead)
- GRD-AC15: QA: a container of the published 1.1.0 started with the one-line command, guide followed → Formward shows the old messages (default)
- GRD-AC15: QA: a Compose install that keeps its own file and the old image name → pulling and starting is enough (default)
- GRD-AC15: QA: a Compose install that takes our new file → pulling and starting is enough, with the same volume and one container (default)
- GRD-D11: the release settings and the guide → the old image is still published, and no end date is promised (default)

#### Criteria
- [x] GRD-AC13: release_test.go, upgrading_test.go (the two names pointing at one fingerprint is looked at after the release)
- [x] GRD-AC15: upgrading_test.go, upgrading_steps_test.go, planning/progress/phase-1/T12-docker.sh (388 checks on real containers at 8310302)

### T13 · Look: waitlists, people, tokens and backups
Status: done
Covers: GRD-AC27, GRD-AC28, GRD-D21
Depends on: T5
Touches: templates (waitlist and broadcast pages, users, account, tokens, access fields, consent, backups), internal/handler/waitlist_admin.go, users.go, tokens.go, oauth.go and backup.go, internal/store/waitlists.go, static/app.css
Builder: screen-builder
Handoff: waitlist.*, settings.* as named in GRD-AC27 and GRD-AC28

#### Why
The rest of the app gets the same look, from the same parts.

#### Interfaces
Consumes: the shared parts (T5)
Produces: nothing

#### Cases
- GRD-AC27: QA: the waitlist states AC27 names, without what comes in later phases → each matches its picture (screens waitlist.list)
- GRD-AC27: a waitlist is created or saved without a name → nothing is saved, the reason is shown, and the rest is still typed in (screens waitlist.new)
- GRD-AC27: a saved address asks for page 9 of a waitlist with 45 people → the last page, not "Nobody yet" (default)
- GRD-AC27: a person is removed → those after them move up one position (default)
- GRD-AC27: a message to 54 people is started → the page and the question before sending both say 54 (screens waitlist.write)
- GRD-AC27: the number of people can't be read → it says unknown, never 0 (default)
- GRD-AC27: a message is written to a waitlist without people → nothing is sent, and it says why (default)
- GRD-AC27: 38 of 40 were sent and 2 failed → the page says 2 failed (screens waitlist.sent)
- GRD-AC28: QA: the settings states AC28 names, without what comes in later phases → each matches its picture (screens settings.users)
- GRD-AC28: a user is added with a name that exists → nobody is added, it says so, and the name is still typed in (screens settings.newuser)
- GRD-AC28: a person looks at their own row in Users → there is no "Remove" (default)
- GRD-AC28: the password is changed → other devices are signed out, this one stays signed in, and the text says so (default)
- GRD-AC28: the page with a new token is left and opened again → the token is not shown (screens settings.tokens)
- GRD-AC28: agents are switched off and an app is connected → a warning, and the app can still be disconnected (default)
- GRD-AC28: "only the forms I choose" is picked and no form is ticked → no token is made, and the choices are kept (screens settings.newtoken)
- GRD-AC28: the list of forms can't be read while making a token → it says so, and not "no forms yet" (default)
- GRD-AC28: an app asks for every permission → only "read" is ticked, and the page shows where the answer is sent (screens settings.approve)
- GRD-AC28: an app that isn't trusted asks for access → the page says so, and the browser is not sent to the app (screens settings.approve)
- GRD-AC28: a picture is uploaded as a backup → it is refused, and nothing has changed (screens settings.backups)
- GRD-AC28: a restore succeeds → after signing in again, a notice says so (default)
- GRD-AC27: 38 of 40 were sent and 2 failed → who failed and why is listed under the number (screens waitlist.sent)
- GRD-AC27: the page for writing to a waitlist of 54 people is opened → it says 54, not "unavailable" (default)
- GRD-AC27: a waitlist that was deleted is opened → the "page not found" page (default)
- GRD-AC27: a waitlist's settings are saved → "Saved." is shown once (default)
- GRD-D21: the page to approve an app → it shows the full return address and the warning under each permission, as today (default)
- GRD-R13: with JavaScript off, a backup is restored → it works (default)
- GRD-AC28: a waitlist, user or token that is gone is opened or removed, and the database fails while a page is made → "Page not found" or "Something went wrong" in the look, with a way back; never bare text (T5's decisions)
- GRD-AC28: a new password is typed → the bar under it has room, and doesn't touch the box's focus ring (T5's screen check)
- GRD-AC28: the account page on a phone, for a user whose name has 60 letters → the name wraps, and the page is no wider (T5's test check)
- GRD-AC28: a new user or a new password has two mistakes → both are shown at once, each at its field, and the focus is on the first (T7's review)
- GRD-AC27: two waitlists are made in the same second → their order is the same every time (T7's review)
- GRD-AC28: the waitlists, people, tokens and backups are read by a screen reader → each page has one main heading, and every column of a list has a name (T7's screen check)
- GRD-AC27: the waitlist pages on a phone → every link and button is at least 44 px to tap, and the example code can be scrolled with the keyboard (T5's screen check)

#### Criteria
- [x] GRD-AC27: waitlist_pages_test.go, waitlist_write_test.go, waitlist_sent_test.go, e2e/settings.spec.ts; tried on the built program; pictures in planning/qa/phase-1/T13
- [x] GRD-AC28: users_page_test.go, tokens_page_test.go, new_token_test.go, backups_page_test.go, e2e/settings.spec.ts; tried on the built program; pictures in planning/qa/phase-1/T13

### T14 · Visitors: a form that is gone says so
Status: done
Covers: GRD-R17, GRD-AC41, GRD-AC42, GRD-D20
Depends on: T5
Touches: internal/handler/submit.go, internal/handler/waitlist_submit.go, templates/form_gone.html (new), handler.Pages
Builder: screen-builder
Handoff: error.pages.2

#### Why
A visitor of someone's website gets a line of bare text and doesn't know whether their message arrived.

#### Interfaces
Consumes: `bare-start`, `bare-end`, `handler.Pages` (T5)
Produces: nothing

#### Cases
- GRD-R17: a signup to a waitlist that no longer exists, from a browser → the same page, saying the signup did not arrive (design §3)
- GRD-R17: the page is shown → it says the message was not sent, and has no link to sign in and no word about Formward (screens error.pages.2)
- GRD-AC41: QA: error.pages 2 in light and dark, at 1280 and 390 → it matches the brief and the other pages without a menu (screens error.pages.2)
- GRD-AC41: a browser posts to a deleted form, and to an address that never existed → the same page with status 404 both times, and nothing is stored (default)
- GRD-AC41: a post to a deleted form that names a page to go to afterwards → the visitor stays on this page (default)
- GRD-AC41: an address with a script in it → nothing of the address is shown on the page (default)
- GRD-AC41: the form can't be looked up because the database fails → status 500, and never the page that says the form is gone (default)
- GRD-AC42: a program that asks for JSON posts to a deleted form, and to a deleted waitlist → status 404 with a short error in JSON (default)
- GRD-AC42: a program that lists JSON among other kinds it accepts → the JSON answer (default)
- GRD-AC42: a form that exists gets a post from a browser and from a program → the same answers as before (default)
- GRD-D20: the address of a form is opened, not posted to, one that exists and one that is gone → the same visitor's page, with no word about Formward (default)
- GRD-D20: a form in a frame of a website is refused, and one is taken → the visitor sees the page in the frame; no page of the app can be framed (default)

#### Criteria
- [x] GRD-AC41: visitor_pages_test.go, e2e/look.spec.ts; tried on the built program; pictures in planning/qa/phase-1/T14
- [x] GRD-AC42: visitor_pages_test.go, every_address_test.go, visitor_rush_test.go; tried on the built program

### T15 · Tests: every package reaches its minimum
Status: done
Covers: T15-AC1, T15-AC2
Depends on: T4, T6, T10
Touches: scripts/cover.sh, .github/workflows/test.yml, and test files of internal/handler, internal/broadcaster, internal/screen/internal/addr, internal/store, internal/backup, internal/auth, internal/mcpserver (T14 owns the tests of the two public handlers)
Builder: adapter-builder

#### Why
The next phases change these packages, and their failure paths have no tests.

#### Interfaces
Consumes: nothing
Produces: nothing

#### Cases
- T15-AC1: a sensitive package at 90.0% → accepted; at 89.9% → the check fails and names it (default)
- T15-AC1: another package, or the start-up code, at 80.0% → accepted; at 79.9% → the check fails (design §6)
- T15-AC1: a package with no tests → it counts as 0% and fails; it is not left out (default)
- T15-AC1: a push to GitHub → the same check runs there (default)
- T15-AC2: a waitlist message is ordered while the sender is idle → it goes out at once, without waiting for the next look (default)
- T15-AC2: the sender is started twice → each person gets the message once (default)
- T15-AC2: the sender crashes in one round → the program keeps running, the crash is logged, and the next round still runs (default)
- T15-AC2: the sender can't read whether one message has people left → that message is not marked as finished, and the others are (default)
- T15-AC2: a submission has no email field, one good address, one bad address, or two email fields → accepted, accepted, refused, refused, as today (default)
- T15-AC2: the database can't be read → every list and count reports the failure, never an empty list or a zero (default)
- T15-AC2: saving a held message fails halfway → nothing of it is kept, and the failure is reported (default)
- T15-AC2: a stored submission can't be decoded → its raw text is shown, not an empty message (default)
- T15-AC2: a backup can't be finished → it is reported as failed, and no partial copy is left (default)
- T15-AC2: an agent asks for 0, a negative number, or more than the maximum of rows → it gets the default, the default, and the maximum (default)
- T15-AC2: an agent's request meets a database error → it is told the request failed, not given an empty result (default)
- T15-AC2: for each added test, the behaviour in its name is broken in a throwaway copy → that test fails with a message about that behaviour (default)

#### Criteria
- [x] T15-AC1 Every package reaches the minimum the project sets, counted by its own tests: 90% of its statements for the sensitive ones, handlers and store included, and 80% for the others and for `main.go`. (cover_test.go; `make cover` at 7bcff8d; the job "cover" on GitHub)
- [x] T15-AC2 Each added test fails when the behaviour it names is broken; none only runs the code. Shown once for each, with the line that was broken, in the task's note. (planning/progress/phase-1/T15-tests.md)

### T17 · Forms: a website may send them as multipart
Status: done
Covers: GRD-R22, GRD-AC50, GRD-AC51, GRD-D25, GRD-D26
Depends on: T14
Touches: internal/handler/submit.go, internal/handler/waitlist_submit.go, a new file beside them that reads a post, README.md, docs/waitlists.md
Builder: logic-builder
Handoff: none

#### Why
A website whose own code sends the form, or whose form has a file field, sends it in a format the app can't read. The message is refused as empty, and the owner never sees it. The owner asked for it on 2026-12-22.

#### Interfaces
Consumes: `VisitorPages` (T14)
Produces: one function that reads the fields of a visitor's post, used by both handlers

#### Cases
- GRD-R22: the same fields sent both ways, to a form and to a waitlist → the same stored data, answer, redirect and confirmation (owner, 2026-12-22)
- GRD-AC50: a hidden trap field, a bad email address, a word of the spam filter, a blocked sender, too many posts → the same result both ways (default)
- GRD-AC50: a field sent twice, an empty one, one without a name, names and text in any script, line ends → as the classic way (default)
- GRD-AC50: text over today's limit → the page "That was too long", and nothing is stored (default)
- GRD-AC50: a post cut off in the middle, or with a wrong or missing boundary → the page that the form could not be read, and nothing is stored (default)
- GRD-AC50: more fields or longer headers of a part than any form has → refused, without using much memory (default)
- GRD-D26: a file is chosen → the message is stored, and shows the file's name with "(file not kept)" in the app, the email, the export and an agent's view (default)
- GRD-D25: a file field with nothing chosen → it is no field of the message (default)
- GRD-AC51: a form where only a file was chosen → it is stored with the name of the file (default)
- GRD-AC51: files that make the post larger than 10 MB → the page "That was too long" (default)
- GRD-AC51: a file's name with a path, HTML or a right-to-left sign in it → shown as text, as any typed value (default)
- GRD-AC51: a file of 9 MB → no file appears on the disk, and the memory in use stays about the same (default)

#### Criteria
- [x] GRD-AC50: sent_in_parts_test.go, e2e/multipart.spec.ts; tried on the built program
- [x] GRD-AC51: sent_in_parts_test.go, e2e/multipart.spec.ts; tried on the built program

### T18 · Spam filter: ordinary names are no random letters
Status: done
Covers: GRD-R23, GRD-AC52, GRD-D29
Depends on: T15
Touches: internal/screen/internal/score (gibberish.go and its tests), docs where the check is described
Builder: logic-builder
Handoff: none

#### Why
The check takes many ordinary names and words for random letters: 26 of 42 tried did, "Schmidt" and "McDonald" among such names. Two of them in one message hold it, and the owner may never look.

#### Interfaces
Consumes: nothing
Produces: nothing

#### Cases
- GRD-AC52: each word of the list, alone in a field → counts as random letters for at most 2 in 100, and the test names those (owner)
- GRD-AC52: a surname, a company and a street, each hard to say, in three fields of one message → it isn't held (default)
- GRD-AC52: every real spam message in the tests → held, as before (default)
- GRD-AC52: random strings of 8, 12 and 20 letters, in small letters, capitals and mixed → at least 9 of 10 count as random letters, for each kind (default)
- GRD-D29: a word that gave points as random letters in the last release, "script" → gives none (owner)
- GRD-R23: names with capitals inside (McDonald, JavaScript, a company in mixed letters) → no random letters (default)
- GRD-R23: a random string beside an ordinary sentence → still found, and the page shows it (default)
- GRD-R23: the breakdown of a message held before → unchanged (default)

#### Criteria
- [x] GRD-AC52: gibberish_names_test.go, gibberish_letters_test.go, spam_test.go, quarantine_submit_test.go; tried on the built program beside the old filter

### T16 · Look: every page, every width, no mouse, no script
Status: done
Covers: GRD-R11, GRD-R13, GRD-AC31, GRD-AC32, GRD-AC33, GRD-AC35, GRD-D1, T16-AC1
Depends on: T7, T9, T11, T13, T14, T17, T18
Touches: e2e, static/app.css, templates
Builder: screen-builder
Handoff: every live screen

#### Why
Each screen was checked on its own. This checks all of them the same way, and keeps checking.

#### Interfaces
Consumes: `e2e/support/pages.ts` (T2) and every page
Produces: nothing

#### Cases
- GRD-R11: a message opened over the list at 390 → it fits the width, and its close, reply and delete buttons are in view (default)
- GRD-R13: with JavaScript off at 390 → every place in the menu can be reached (default)
- GRD-AC31: every page and state on the list, at 320, 390, 768 and 1280 → the page is no wider than the screen (default)
- GRD-AC31: a form name, a sender and a field value of 200 characters without a space → they wrap or are cut, and the page stays as wide as the screen (default)
- GRD-AC31: a long address in a box to copy from, at 320 → only the box scrolls, not the page (default)
- GRD-AC32: at 390, each list (inbox, quarantine, forms, rules, signups, users, access tokens, connected apps, broadcasts, search) → each entry is stacked, with nothing cut off at the side (screens shell.parts.4)
- GRD-AC32: at 390, each action of an entry → it is in view without pushing sideways, and at least 44 by 44 pixels (design brief)
- GRD-AC33: every page and state on the list, in light and dark, checked by an outside tool → no text under 4.5 to 1, and no field border or meaningful icon under 3 to 1 (default)
- GRD-AC33: unread, picked and focused rows, notices, field errors and hint text in empty fields → the same limits hold (default)
- GRD-AC35: with JavaScript off, each action on a written list of the app's actions is done once → the same result as with it on (default)
- GRD-AC35: with JavaScript off, two messages are picked in the inbox and two in the quarantine → they can be deleted together (default)
- GRD-AC35: with JavaScript off, Overview is set to 90 days and the inbox to 50 rows → each has a button that applies it (default)
- GRD-AC35: with JavaScript off, a backup file is chosen → it can be restored (default)
- GRD-AC35: with JavaScript off, a form's webhook is tested → the result is shown on a page (default)
- GRD-D1: a device in light and one in dark → every page on the list takes the colours of the chosen look for that setting (owner, 2026-12-21)
- GRD-AC31: the sign-in page between 721 and 1000 wide → the name Formward stands beside the mark, as at other widths (design brief)
- T16-AC1: the list of pages not yet moved is read → it is empty, and a new page made without the shared parts fails the test (default)

#### Criteria
- [x] GRD-AC31: e2e/every-page.spec.ts (111 pages and states at four widths; the sign-in name at 11), e2e/names.spec.ts; tried on the built program in three browsers
- [x] GRD-AC32: e2e/every-page.spec.ts (15 lists; what a press hits); tried on the built program in three browsers
- [x] GRD-AC33: e2e/every-page.spec.ts (axe and measured pixels, both looks), e2e/helpers.spec.ts; tried on the built program in three browsers
- [x] GRD-AC35: e2e/no-script.spec.ts (40 actions, with a script and without)
- [x] T16-AC1 The list of pages not yet built from the shared parts is empty. (moved_test.go)
