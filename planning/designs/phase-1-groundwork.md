# Groundwork: technical design

Status: Approved (owner, 2026-12-21)
Phase: 1 · Boards: `design/brief.md` and `design/batch-1/`, `batch-3/`, `batch-4/`, `batch-5/` (the states named in `specs/groundwork.md`) · Research: §8 here · Code map: auditor at 906469c, 2026-12-21
The owner approved every choice below on 2026-12-21, the ones marked (default) included.

## 1. What changes, in one paragraph

The old name is replaced everywhere in one mechanical commit, then the few places an existing install depends on get a bridge: the data file, the command, the image and leftover files. The stylesheet's token layer is replaced by the chosen look, with a light and a dark set, and the templates are restyled in groups. Emails are built in one new leaf package that renders text and HTML. Before all that, the tests become fast, and browser tests are added, so the rest can be checked cheaply. **No table or column changes in this phase**, so version 1.3.0 can still open the database if someone goes back.

## 2. Data model

Nothing is added or changed. The upgrade test uses a database filled by a program built from the tag `v1.3.0`, and a smaller one from the published 1.1.0 image. Dates that run out after 30 days are moved forward on the test's own copy. The databases are kept as test files. The first holds 2 users, 3 forms with different settings, accepted and held submissions with their reasons, a waitlist with a broadcast, filter rules, an access token, a connected app. The script that made them is beside them. Their people and secrets are made up.

Self-hosted and hosted do not differ in this phase.

## 3. Modules

| Package | What it adds or changes |
|---|---|
| `go.mod` | module path `github.com/barancezayirli/formward`; every import follows, in a commit of its own |
| `internal/store` | `passwordCost() int`: 12, and the library's minimum inside a Go test binary (`testing.Testing()`). `APITokenPrefix = "fwd_"`, `RefreshTokenPrefix = "fwr_"`; lookups are by hash of the whole token, so old ones match |
| `internal/config` | `ResolveDBPath() (string, error)`, the only place that knows the default path; `Load` panics on its error, the commands print it and exit 1 |
| `internal/backup` | new names for uploads and for the download from the page (the command keeps its file name); `SweepStagedUploads` clears the old and the new pattern |
| `internal/auth`, `internal/flash` | cookies `formward_session`, `formward_flash` |
| `internal/letter` (new leaf) | `type Letter struct { Brand, Title, Intro string; Facts []Fact; Body []Span; Items []Item; After string; Button *Link; Foot string }`, `type Fact struct{ Name, Value string }`, `type Item struct{ Title, Note, Value string }`, `type Link struct{ Text, URL string }`, `type Span struct{ Text string; Own bool }` (only in an owner's own text do addresses become links), `func Render(l Letter) (text, html string, err error)`. Imports nothing from `internal/`. Phase 2's account emails use it too |
| `internal/mail` | `SendLetter(to, subject string, l letter.Letter) error` replaces `SendMail`; `SendNotification` keeps its signature. One function writes every header, for both |
| `internal/handler`, `internal/broadcaster` | their mail interfaces become `SendLetter(to, subject string, l letter.Letter) error`; the digest and the waitlist emails build a `Letter` |
| `internal/handler` | the held panel uses `splitSubmissionFields` and `hiddenBlocks`, as the accepted reader does; the markup of both is one shared template, `message-fields`, in `parts.html`. Overview loses the small charts; the chart code stays for the cards of the forms. A held message is found by its id, not on the first page of the list. A missing form or waitlist answers a browser with `form_gone.html` and a JSON client with JSON |
| `internal/cli` (new) | the commands, taken out of `main.go` so that a test can call them (§3a) |
| `templates/parts.html` (new) | the shared parts (§3a) |
| `static/app.css` | tokens for light and dark (`@media (prefers-color-scheme: dark)`), then the components of `design/formward.css`, without the rules only later phases use |
| `static/app.js` | an opened held message is scrolled to and gets the focus, on every width; the collapsed menu reads its old setting once |
| `internal/handler` (`Base`) | `NotFound(w, r)`, the one answer for something that is gone, instead of six lines of bare text; `senderLabel` is the one rule for a sender's name, used by the pages too |
| `internal/store/aggregates.go` | "held in the last N days" counts the same days as the chart |
| `internal/broadcaster` | fills in the name, email and position with the function the confirmation uses, moved to `internal/letter`; its store interface gains the waitlist's name and the signup's |
| `scripts/cover.sh`, `.claude/workflow.conf` | `main.go` at 80%; the new files `forms.go` and `submissions.go` stay under the strict review; `e2e/support/pages.ts` counts as a shared file |
| `Dockerfile` | the program is `formward`; `dsforms` is a link to it |
| `docker-compose*.yml` | the image is `formward`; the service and the volume keep their names, on the kept list. `docker compose exec dsforms ./dsforms backup create` fails if the service is renamed `[RAN]` |
| `.env.example` | `DB_PATH` is left commented out, so the app finds the file |
| `.github/workflows/docker-publish.yml` | one build, tagged as `ghcr.io/<owner>/formward` and `ghcr.io/<owner>/dsforms` |
| `.github/workflows/test.yml` | the Go tests and the browser tests are two jobs that run side by side, also on pushes to `feature/**` |
| `e2e/` (new) | Playwright, Chromium; its own `package.json` and lock file. It starts the built program on a temporary folder. It never ships |
| `docs/upgrading.md` (new) | the upgrade guide |

Rules this follows: `AGENTS.md` §3 (leaves stay leaves, interfaces declared by the consumer, all SQL in the store), §4 (five Go dependencies: none is added), §6 (no `<style>` in a page template, tokens in one place, everything works without JavaScript).

**Decision records to write:** the shared parts, with the rule added to `AGENTS.md` §6; the packages `internal/letter` and `internal/cli`, added to §3; and Node as a tool for browser tests, never for the product.

## 3a. Shared parts and modules

The owner's words (2026-12-21): "make sure the design has shared components, not million small ones", "modularity also must".

**Today:** 440 inline styles, 125 cards and 98 buttons written by hand in the templates, and six shared template parts that a page can reuse. `store.go` is 1,720 lines and `main.go` 1,302.

**One small set of parts builds every screen, in this phase and the later ones.**

| Part | What it is for | Variants, and no others |
|---|---|---|
| Page head | title, one line, the page's main actions | with or without a way back |
| Card | one group of things | plain, danger |
| List | rows of anything: messages, held messages, people, tokens, rules | a table on a wide screen, stacked rows on a phone |
| Person | round letter, name, email | normal, unread |
| Button | one action | main, second, quiet, danger; normal and small |
| Field | label, input, hint, error | input, text area, choice, switch, tick box |
| Tag | one short fact | plain, blue, red |
| Notice | something to know or fix | info, warning, error |
| Empty | nothing here yet, and what to do | in a card, or a full page |
| Number | a figure with its label | with or without a chart |
| Message | the fields a person filled in, then the message | accepted, held |
| Question | asks before something that can't be undone; one box for the whole app, and the browser's own when it can't be shown | none |
| Code | something to copy | one line, a block |
| Side panel | details beside a list | none |
| Bar | what can be done with the picked rows; tabs; pages of a list | picked rows, tabs, pages |
| Bare page | a page without the menu: sign in, thank you, errors, approve an app | none |

Rules:
- The parts that take only values are template parts in one file, `templates/parts.html`. The ones that hold other content (card, list, side panel) are one CSS class each.
- Spacing between parts comes from three layout classes: `stack`, `cluster`, `split`. An inline `style` is allowed only for a value the server works out, such as the width of a bar.
- The stylesheet has four sections, in this order: tokens, layout, parts, and the few rules a single page needs.
- A screen that seems to need a new part uses an existing one, or the design changes first. Nobody adds a part inside a page's task.
- A test keeps it so: it fails on an inline style with a fixed value, on a colour outside the tokens, on a class that is used but not in the stylesheet, and on one that is in the stylesheet but not used.

**Code is cut the same way.**

| Now | After |
|---|---|
| `internal/store/store.go`, everything together | the same package, one file per subject: `store.go` (open, close), `schema.go`, `users.go`, `sessions.go`, `forms.go`, `submissions.go`, `waitlists.go`, `broadcasts.go` |
| `internal/handler/admin.go`, forms and messages together | `forms.go` and `submissions.go` |
| commands inside `main.go`, untested | a package `internal/cli`: `Run(args []string, out, errOut io.Writer) int`. It imports `config`, `store`, `backup`, `mcpserver`; nothing imports it but `main.go` |
| the list of pages written three times | one list, `handler.Pages`, read by `main.go` and by the tests |
| each email put together where it is sent | `internal/letter`, one layout for all |

Moving code between files changes no behaviour, and is a commit of its own, so it can be read as a move. Phase 2 then adds organizations as new files and packages beside these, not inside a large one.

## 4. Behaviour at the edges

| Row | When | What happens |
|---|---|---|
| E1 | `DB_PATH` is set | it is used, whatever other data files exist; E6 still holds for it |
| E2 | `DB_PATH` is not set, `/data/dsforms.db` or `/data/dsforms.db.rollback` exists, `/data/formward.db` does not | `/data/dsforms.db` is used |
| E3 | `DB_PATH` is not set, only `/data/formward.db` exists, or nothing does | `/data/formward.db` is used |
| E4 | `DB_PATH` is not set and both an old file (or its parked copy) and a new one exist | the server and the commands refuse: "Found both /data/dsforms.db and /data/formward.db. Set DB_PATH to the one to use." |
| E5 | `/data` can't be read | the error is shown; the app does not guess and does not start |
| E6 | the data file is missing and its parked copy (`.rollback`) from an interrupted restore is there, for any path | the server and every command refuse and name the parked file, instead of creating an empty database |
| E6a | the data file is missing or empty and its log (`-wal`) has something in it | the server and every command refuse and name the log and its data file; with no path set, for either name (T6) |
| E6b | a restore was cut off and the log it set aside (`.rollback-wal`) has something in it | the refusal names it beside the parked data file; both are moved back (T6) |
| E7 | A value a visitor or an operator typed reaches an email header | line breaks are removed, and a name with accents is encoded so that it reads right |
| E8 | A value a visitor typed reaches an email's HTML | it is escaped; an address in it is plain text, not a link |
| E9 | Part of a page could not be loaded | today's warning, in the new look: "Some data could not be loaded, so counts here may be wrong or missing." |
| E10 | A page is asked for as a fragment for the side panel | the same part of the page as today, in the new look |

## 5. Risks

| Risk | How we'll know | Then |
|---|---|---|
| An install starts empty after the upgrade | the upgrade test on a 1.3.0 database, and the QA round on a real 1.3.0 container | this blocks the phase |
| Someone copies new instructions and their install starts on an empty volume | the volume name never changes, and the guide says to keep it | the guide shows how to point back at the old one |
| Cheap password hashing reaches the real program | a test builds the program, starts it, and reads the strength of the stored password | this blocks the task |
| A restyled page loses a part it had | the page tests that name each page's parts stay, and `ui-checker` compares with the live screen | the part comes back |
| Email programs show the HTML badly | simple tables and inline styles, checked in Mailpit in light and dark; real programs are checked before the release | the plain text is always there |
| Browser tests become flaky | each waits for a named condition; none sleeps | a flaky one is a bug |

## 6. Decisions

| Decision | Choice | Who |
|---|---|---|
| The look, in light and dark | `design/formward.css` | (owner, 2026-12-21) |
| No mutation testing until the first version is ready | kept | (owner) |
| One small set of shared parts; modular code | §3a | (owner, 2026-12-21) |
| Which parts, and how the files are cut | §3a | (default) |
| Fast tests | password hashing at its minimum strength inside Go tests only. There is no setting for it | (default) |
| Browser tests | Playwright with Chromium in each phase, all three browsers before the release | (default) |
| Theme | follows the device, no switch | (default) |
| Module path and links | renamed now; links to the repository work once the owner renames it on GitHub | (default) |
| Emails | restyled in this phase, since "every existing screen" includes them | (default) |
| Coverage of `main.go` | 80%, not 90%: once the commands are out, what is left is starting the server | (default) |

## 7. Still open

Nothing.

## 8. What was measured or checked

- `[RAN]` 2026-12-21, on a busy machine: with cheap hashing in tests, every Go test with `-race` finishes in about a minute; the slowest package takes 19 seconds. On GitHub the same package took 679 seconds with full hashing, and the whole run about 17 minutes.
- `[RAN]` the built program with that change still stores the password at strength 12, and is 0.1% larger.
- `[RAN]` a renamed Compose service leaves the old container running and breaks scheduled commands, so it is not renamed.
- `[RAN]` the newest published image is 1.1.0. Versions 1.1.1 to 1.3.0 have a tag but no image: the tag is pushed with a token that starts no other workflow (`auto-tag.yml` says so). `RELEASE_PAT` is needed, or the image is published by hand.
- `[CODE]` tokens are looked up by the hash of the whole token; the prefix is never checked.
- `[DOC]` GitHub redirects a renamed repository's pages and git addresses, but not its GitHub Pages site: https://docs.github.com/en/repositories/creating-and-managing-repositories/renaming-a-repository
- `[⚠]` No official page says whether an image name on ghcr.io follows a rename. We don't depend on it: both names are written out.
- `[⚠]` A new image package may start private. The release list tells the owner to check it.

## 9. For the owner on release day

1. Rename the repository on GitHub, and don't use the old name again: that breaks the redirects.
2. Check that the `formward` image is public.
3. Set `RELEASE_PAT`, or start the image workflow by hand: otherwise the release publishes no image. Check that it may still write to the old image name.
4. The website's address changes and the old one stops working, unless it has its own domain by then.
