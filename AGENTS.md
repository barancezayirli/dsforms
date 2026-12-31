# Formward — Agent Guide

A form backend for websites: open source, self-hosted or hosted. Go + SQLite +
Docker, one binary, no runtime dependencies. Formward is a new name: the image
and the program inside it keep the earlier one until the tasks that rename them,
and `internal/oldname/kept.go` lists every place where it still stands, with why.

This is the working agreement for anyone — human or agent — changing this repo.
`CLAUDE.md` points here; keep the detail in this file only, because two copies of
a rule is how one of them ends up wrong. Section numbers are cited from code
comments, so don't renumber them.

Most of what follows is a rule with a scar behind it. Where a section explains
*why*, that is a bug this codebase actually shipped, not a hypothetical.

**What the product is, decided by the owner:**

- **The whole product is open source**, the hosted version included.
- **Self-hosted gets every feature, with no limits.** Organizations, with
  sign-up, plans and billing, are the only hosted-only part. A self-hoster never
  sees plans or billing.
- **An existing install keeps working**: it upgrades in place with its data, its
  form addresses and its settings.
- **Plans are settings**, changed without a release. Over a plan's submission
  limit, messages are kept for a month and the owner is asked to upgrade; none
  is thrown away on arrival.
- **No AI in the app.** AI features ship as MCP tools and skills.
- **Running costs stay close to hosting only.** A paid service is never required.

---

## 1. Quick start

```bash
cp .env.example .env        # set SECRET_KEY at minimum
make dev-up                 # app on :8080, Mailpit on :8025
make test                   # go test ./... -race -count=1
```

Default login is `admin` / `admin`; the admin warns until it is changed.

---

## 2. Development workflow

How a change gets from an idea to a release. Contributing by hand? Read
[`CONTRIBUTING.md`](CONTRIBUTING.md) and §3–§9; the rest of this section is how
the maintainer's agents work.

### The branches

| Branch | Holds |
|---|---|
| `main` | what users have. **Every merge into it publishes a version** (tag, changelog, Docker image). Only the maintainer merges |
| `release/formward` | the next version. All work starts here and comes back here |
| `feature/phase-N` | one phase of the build plan, merged into the release branch when it is finished |
| `phase-N/t<n>-<slug>` | one task, merged into its phase |
| `fix/<slug>` | an urgent fix for today's users: from `main`, a small PR to `main`, then `main` is merged into `release/formward` |

`release/formward` merges into `main` once, when everything is ready. That is the
release. Never commit source to `main`; never squash or force a push.

### The cycle

| Step | Skill | Ends with |
|---|---|---|
| Think it through with the owner | `brainstorm` | features and a build plan |
| Plan a phase: screens if any, design, spec, tasks | `brainstorm`, `write-spec`, `write-task` | **one approval by the owner** |
| Build it, review it, test it, merge it into the release branch | `run-epic` | a report |
| Release | `release` | a pull request the maintainer merges |

The plan is approved before any test or code is written; silence is not approval.
A phase then runs without asking, and stops only for a question that changes the
scope or is hard to undo, a Critical finding still open after two fix attempts,
or something only the owner can do.

**A new session:** read this file, then `planning/build-plan.md` and the newest
`planning/progress/phase-N.md`. An unfinished phase resumes with
`/run-epic <N>`. Otherwise the next phase in the build plan is planned with the
owner; with no build plan yet, that is what to make first.

### Where things are

| What | Where |
|---|---|
| Requirements, in the owner's words | the maintainer's board (`.claude/workflow/guides/board.md`) |
| Bugs and requests from outside | GitHub issues |
| Features, build plan, designs, specs, tasks, decisions, progress, reports | `planning/` ([its README](planning/README.md)) |
| Guides for users | `docs/` (published by GitHub Pages) |
| Skills, agents, hooks, gates | `.claude/` ([its README](.claude/workflow/README.md)) |

**This repository is public.** Prices, business plans, customers, how the hosted
service is run, and a security weakness that isn't fixed yet stay on the board.
Creating an issue or a pull request publishes it: show the text and get a yes
first.

### The gates

`.claude/workflow/scripts/run-gates.sh` runs the lines of `.claude/workflow.conf`:

- **Every task:** failing tests first, the build, one review, the tests of what
  changed, and the browser tests of a changed page.
- **Every push of the phase's branch:** the full suite without the long tests, once,
  on GitHub, for all tasks that were merged since the last one.
- **Every phase:** the long tests, the gap analysis, one full review, every test with `-race`,
  the browser tests in Chromium, the QA round, the report.
- **Before the release:** six reviews and a security review, three browsers,
  coverage minimums (90% for sensitive packages, 80% elsewhere), and an upgrade
  of an install made with the last release.

A line counts as covered whichever package's test runs it, so a package is held to
its minimum by the tests of all packages together, never by its own alone.

There is no mutation testing until the first version is ready; then it is decided
again. §7's "break the code and watch the test fail" still applies by hand.

**Every review finding is fixed.** Nothing is deferred on your own judgement: one
you believe is wrong or out of scope goes to the owner with your reasoning, and
the owner decides whether it becomes a task, gets fixed, or is dropped.

### Sensitive areas

A mistake here loses data, lets someone in, or can't be taken back. They get an
Opus review for each task and the higher coverage minimum. The paths are
`sensitive=` in `.claude/workflow.conf`:

sign-in and sessions · OAuth and tokens · the MCP server · the spam decision ·
the database and its schema · backups · webhooks, email and any address somebody
else typed · organizations, plans and billing, once they exist.

### Parallel work

At most two building agents at once, each in its own worktree beside this
repository (`../formward-T<n>`) with its own slot, 1 or 2.

### Start the app

```bash
D=$(mktemp -d)            # disposable data
go build -o "$D/app" . && DB_PATH="$D/app.db" BACKUP_LOCAL_DIR="$D/backups" \
  SECRET_KEY=local-only-not-a-secret-0123456789abcdef \
  BASE_URL=http://localhost:808<slot> LISTEN_ADDR=:808<slot> "$D/app"
```

The hosted service starts the same way, with a folder in the place of `DB_PATH`, the
settings of `docs/hosted.md` and a first plan (`"$D/app" plan set …`, same settings). It
needs a mail server for its links; Mailpit is one.

Stop it by its pid or port, never by a name pattern. `make dev-up` runs it in
Docker on `:8080` with Mailpit on `:8025`, for anything that sends email.

### QA round

At a phase's end, every acceptance criterion is checked by hand in the running
app, as a person would:

1. Build and start the app as above on empty data, and once on a copy of a
   database made by the last release. What is hosted only: the hosted service, on
   an empty folder.
2. For each criterion: do it, look at the result, and save the evidence (a
   screenshot, a response, a row) in `planning/qa/phase-N/`. A test passing is
   not evidence.
3. Submit forms the way a website does: a plain form post and a JSON one, from
   another origin, with field names a stranger picked.
4. Check the self-hosted install shows nothing about plans, billing or
   organizations.
5. Test data only. No real person's data in a file here.

Run the thing: bugs this suite has been green through include a CSS comment that
silently swallowed the webfont, a drawer needing five presses of Back to close,
and a login page injected into an overlay. Thirty seconds in a browser caught
each.

---

## 3. Architecture

### Layers and dependency direction

Dependencies point one way. Nothing below imports anything above it, and there
are no cycles.

```
main.go        config, store, start — no logic; routes.go builds the handlers
  │            and the route table, router.go what stands before them
  │            all, mcp.go /mcp, pages.go the embedded files. main.go also
  │            constructs mail, webhook and broadcaster, and routes.go wires
  │            them into handler through the interfaces handler declares.
  │            hosted.go is the hosted service's front door: it asks service
  │            who may, and has orgs open that organization's routes().
  │            hosted_owner.go is the door of the agent of whoever runs it,
  │            below /service/, with the tools of ownermcp on service
  └── handler  HTTP: request → store/domain calls → template
        ├── auth                        sessions, on top of access
        ├── backup                      copies and restores a database; on dbconn and sqlfile
        ├── store                       forms, messages, waitlists: their SQL; a data file whole
        │     ├── tags                  what a tag on a message may be
        │     ├── access                people, sessions, tokens, connected apps: their SQL
        │     └── dbconn                opening a database, its queue of writers
        ├── screen                      the hold/accept decision, sealed
        ├── roles                       what each role may do in an organization
        ├── mcpserver                   the MCP surface; owns the token scopes
        ├── website                     the pages of the hosted service for whoever is not signed in
        ├── redact                      what a stranger wrote that is not language
        ├── letter                      the one layout of an email, and its blanks
        ├── sender                      who wrote, the text, the cut for a list, reading an address, what a link is
        ├── fields                      what a form accepts: any field, or the chosen ones
        ├── setup                       the rules for setting up a form, and what of it waits
        ├── freebie                     the rules for what a form gives: its file or link
        ├── urlsafe                     which URLs we hand out or call
        ├── reach                       calling an address that somebody typed: the guard
        ├── twenty                      the calls to Twenty, on reach and sender
        ├── logline                     what a line of the log may name of what came from outside
        ├── underway                    what goes on in the background, for a stop to wait for
        ├── steps                       what happens after a submit: the runs, done and tried again
        ├── oauth                       the OAuth protocol rules: PKCE, redirects,
        │                               registration, consent signature, metadata
        ├── pay                         the words of paying: what is sold and bought
        └── ratelimit · flash · safe
```

`handler` imports `mcpserver` for one thing only: the `Scope` value set, which
the token page renders as checkboxes and validates a submitted form against.
That is the same arrangement as `handler` → `screen`, and it points the right
way — `mcpserver` is the package that owns what a scope means, so the
alternative is a second list of scopes in the template, maintained by memory.
Nothing else crosses that edge, and `mcpserver` imports no handler.

Verified with `go list -f '{{join .Imports "\n"}}'`, not from memory:

- `handler` → access, auth, backup, date, dbconn, fields, flash, freebie, letter, logline, mcpserver, oauth, plan, ratelimit, reach, redact, roles, safe, screen, sender, setup, sheet, sqlfile, steps, store, tags, twenty, underway, urlsafe, weekly
- `cli` → access, backup, config, mcpserver, orgs, pay, plan, sender, service, sqlfile, store, stripepay, underway
- `orgs` (opens, keeps and closes the databases of organizations; no page, no HTTP) → store, underway, urlsafe
- `takeout` (the file with everything of an organization) → fields, freebie, screen, sender, service, sheet, store
- `sheet` (the one writer of CSV, for a download and for that file) → sender
- `service` (the main database of the hosted service) → access, dbconn, pay, plan, roles, safe, sender, sqlfile, underway
- `hosted` (the hosted service's own pages, an organization's limits between its two
  databases, and what goes on when nobody asks: the nightly round and the emails of
  organizations nobody opens) → access, auth, broadcaster, flash, handler, letter, oauth, orgs,
  pay, plan, ratelimit, roles, safe, sender, service, sqlfile, steps, store, takeout, twenty, underway, urlsafe,
  usage, date, legal, weekly
- `ownermcp` (the tools of the agent that runs the hosted service) → mcpserver, plan, sender, service, sqlfile.
  `hosted_owner.go` alone wires it
- `website` (the hosted service's website; it is given all that it shows and asks nobody: no database, no
  Stripe) → handler, legal. `hosted.go` wires it
- `usage` (what the hosted service tells OpenPanel of visits and steps: what is cut off, the numbers,
  the queue) → reach, underway, weekly. Only `internal/hosted` imports it
- `weekly` (the usage data of an install, for both ends: what a report is, its checking, and the sender of
  an install) → reach, underway. `store`, `handler`, `usage`, `hosted` and the program's root import it
- `legal` (the four legal texts of the hosted service, filled in) → date
- `steps` (the runner of what follows a submit, and what a doer of a kind of step is) → fields, safe, store, underway
- `skills`, beside `internal/` (the three ready-made skills for a person's own agent, their texts
  built in; a new one is a file there and a card in `internal/handler/tokens_skills.go`) imports nothing.
  `handler` imports it
- `store` → access, dbconn, fields, freebie, logline, plan, screen, sender, sqlfile, tags, weekly · `access` → dbconn, sender, underway · `dbconn` → sqlfile
- `fields` (what a form accepts, judged from values alone) → sender
- `setup` (the rules for setting up a form; it reads and writes nothing but for the guard and the plan
  that it is handed; the pages ask it, so that no rule is a page's alone; decision record 0009) → fields, freebie, letter, plan, reach, screen, sender, store, tags, urlsafe
- `freebie` (reads and writes nothing) → sender, urlsafe
- `screen` → sender · `config` → screen, sender, sqlfile · `broadcaster` → letter, steps, store, underway
- `mcpserver` → access, dbconn, fields, logline, plan, redact, roles, screen, sender, setup, steps, store, tags
- `auth` → access, store · `webhook` → reach, sender, steps, store · `mail` → fields, letter, sender, steps, store · `ratelimit` → underway · `underway` → safe, sender
- `backup` → dbconn, sqlfile
- `letter` → sender
- `reach` (the one guard of a typed address, as it is saved and at every call, with the words for why a call failed) imports nothing
  from `internal/`. Whoever calls such an address imports it, `webhook` and `twenty`, `handler`, which
  asks it about an address before it is saved, `usage`, for its words of why a call failed, `weekly`, for these, its client and its question just before a connection, and the program's root, which says what the guard guards
- `twenty` (alone knows Twenty: its requests, what each answer means, the step that saves a person
  there and the turns of all who call it) → reach, sender, steps, store.
  `handler` imports it for the pages of the connection and of the step; the program's root makes the
  `Turns` through which all of them call
- `stripepay` (alone knows Stripe, and alone imports its library; decision record 0007) → pay.
  `hosted` declares the interface it fills (`Till`), and `hosted.go` and `cli` make it
- `date` (how a day is written in a sentence), `flash`, `plan` (what a plan of the hosted service allows), `redact`, `roles`, `safe`, `sender`, `sqlfile`, `tags` (what a tag may be) and `urlsafe` import nothing from `internal/`
- `oauth` → sender (for the cut of a long name of an app; owner, 2026-12-31)
- `pay` → plan (for the number of days a held message may be kept, which both judge)

`backup` used to import `store`, for the one parameter of a restore, which called
methods on it. Naming those in an interface `backup` declares itself dropped the
import entirely. That is the rule below applied to a package that was already
written — the dependency was never real, only spelled that way.

Note what `handler` does *not* import: **`mail`, `webhook` and `broadcaster`**.
It reaches all three only through interfaces it declares itself, which is the
rule below made concrete. Run the command rather than trusting this block — the
diagram claimed `mail` for two rounds because nobody did, and it claimed
`broadcaster` imports `screen` until someone did.

**Rules that follow:**

- **Who may do what is `internal/roles`, one table.** A route says its action where
  it is registered (`may(roles.Delete)`, `Base.Asking`), or why it asks none
  (`handler.Open`); a tool stands in `toolActions` of `mcpserver`; a button asks
  the same action as its route (`{{if .Can "delete"}}`). No handler and no
  template names a role. Nobody said who: nobody may.

- **An email is a `letter.Letter`, and only `mail` sends it.** `letter` makes both
  versions; `mail` writes the head, in one function. `letter` asks `sender`, to
  cut a person's name as a list does, and nothing else of ours. A colour of the look stands
  in `internal/letter/letter.html` too, because an email can't use `app.css`.
  Which field names the sender, which is the text and how a list cuts it are
  `sender`'s, for pages and emails alike. Which field has their address is
  `fields.Rules.Address`'s, and every place asks it (`person_address_guard_test.go`). So is reading an email address: who takes
  one and who sends to it ask `sender.ReadAddress`.

- **Leaves stay leaves.** `flash` and `safe` import nothing from `internal/` at
  all; `ratelimit` imports only `underway`, which imports only `safe` and `sender`. That is
  what makes them testable without a database.

  `safe` is the one permitted exception to a leaf importing anything, because it
  has no dependencies of its own and every layer needs it: a goroutine anywhere
  that is not guarded can take the process down. Anything else in a leaf is a
  design error.

  `redact` is a leaf for the reason `safe` is one: two packages need it and
  every other home inverts the direction. It is deliberately not part of
  `screen`, which owns one thing — the hold/accept verdict. Removing a forged
  chat turn before an MCP client reads a message is not a verdict, and filing it
  under `screen` would imply these findings move the spam score. They do not,
  and making them do so would silently change hold decisions on upgrade for
  every existing deployment.

- **`screen` is a sealed subtree, not a leaf.** Its public surface is one file;
  the implementation lives in `internal/screen/internal/{addr,rules,score,repeat}`,
  which Go forbids any package outside `internal/screen` from importing. That is
  a compiler rule. It exists because the hold/accept decision previously had
  three owners — the handler decided sender validity, the store decided the
  stored form of a rule, the matcher decided the compared form — and a filter
  bypass was found in the seam between two of them in three consecutive review
  rounds. `store` and `config` import `screen` for the types they persist and the
  threshold bounds; nothing can reach past it.
- **All SQL lives in `store`, `access` or `service`**, by what it is about: forms,
  messages and waitlists in `internal/store`; people, sessions, tokens and
  connected apps in `internal/access`; organizations, plans and billing in
  `internal/service` (decisions 0004, 0005). `store.go` alone asks `store` and
  `access`: it makes an install's file and judges a backup. `dbconn` holds no
  statement on any of them. Handlers never touch `db.Query`. A handler that needs
  data needs a method.
- **What only the hosted service has stands apart** (decision 0006). An install
  runs nothing of `internal/service`, `internal/orgs`, `internal/takeout`, `internal/hosted`, `internal/ownermcp`, `internal/website`, `internal/legal` or `internal/usage`; `cli`
  imports the first two for the commands that are there when `HOSTED_DIR` is set, and
  of the rest only `hosted.go`, `hosted_owner.go`, `hosted_usage.go` and `internal/hosted` import them, and `ownermcp` `service`. Its rules are kept by the database (constraints
  and triggers in `service/schema.go`), and the sentence a person reads is made
  from the refusal, not from a look before the write.
  A start makes anew each trigger that has another text, so a corrected one is
  corrected where it stands, and changes no other.
- **An install's file holds both; an organization's database has no people.**
  `store.New` and `store.Open` are an install's, `store.OpenWork` and
  `store.OpenWorkThere`, which makes no file, an organization's; `orgs` alone
  calls these. `access` and `dbconn` import nothing of forms and messages.
- **Interfaces are declared by the consumer**, never by the implementer.
  `handler` declares an interface for each service capability it consumes;
  `auth` declares `SessionStore`; `broadcaster` declares its own `Store` and
  `Mailer`. What only the hosted service wires is pinned in `hosted.go`. Satisfaction is checked by the compiler where `routes.go` wires the
  concrete type in, and pinned explicitly in the `var _` block at the top of
  `main.go` — a new consumer interface belongs there too. `broadcaster` pins its
  own with `var _ Store = (*store.Store)(nil)`.
- **`config.ResolveDBPath` is the only place that knows where the data is.** It
  looks and never creates, moves or removes. `DB_PATH` wins; unset, it is
  `/data/formward.db`, or the file an earlier install has under the old name, and it
  refuses where opening a file could show an empty install beside data. Every
  command and the server take the path from it.
- **A data file that was found is never made again.** `ResolveDBPath` returns a
  `DataFile`. Unless it is `New`, it is opened with `store.Open`, which makes no
  file; `store.New` makes one. The file can be gone between the look and the open,
  and an empty one in its place looks like the owner's data.
- **Writers wait in one queue** (`internal/dbconn/queue.go`), in the order they
  came; readers never do. SQLite by itself hands the turn to write to whoever
  asks at the right moment. A write waits for its turn before it takes a
  connection: write through `conn()` or `dbconn.Queued`, never the pool as it is.
- **A restore is one write** (`backup.Restore`, `Store.CopyFrom`). All that can fail
  for a reason of the upload is done on the staged copy; then SQLite copies it into
  the database in service, with its turn in the queue. No file is moved, no
  connection closed, nothing undone. Do not bring back a swap: each of its steps
  needed a rule of its own, and three times one was missing.
  An organization put back (`formward org restore`) is `backup.RestoreOrganization`,
  whose one write (`store.Restoring.Replace`) takes the rows out and puts the copy's
  in: it makes and drops no table, index or trigger in the file in service.
  The main database's turn is taken only once those rows are in. A database whose file
  is gone is made beside its place (`orgs.Build`) and given it by a link, which never
  takes the place of a file.
- **Nothing opens the data file beside SQLite.** Closing such a handle drops
  every lock the program has on the file (`own_file_test.go` lists who may open a
  file).
- **A database's address is made by `internal/sqlfile`**, never by adding `?` to a
  name: a name can hold `?`, `#` and `%`.
- **`cli` runs the commands** and only `main.go` imports it. It never calls
  `os.Exit` and never loads the server's settings.
- **`main.go` holds no business logic**, and there is no global state outside it.

### Adding a package

Check first whether the logic belongs in an existing leaf. A package earns its
place when it has its own vocabulary and is testable alone — `internal/screen`
qualified (the whole hold/accept decision, no database); one helper function
usually would not.

**The front door** (`hosted.go`) asks for the session and the membership at each
request, before anything of an organization is opened, and an error there is
never "yes" and never "not there". A page that only an install has is left out of
`appRoutes` and, by `Base.Hosted`, out of the menu.

`internal/safe` is the deliberate exception and worth stating so nobody deletes
it on that rule: it is a single function, but it is needed from `main`,
`handler`, `broadcaster` and `underway`, and every other home would invert the
dependency direction.

### Modularity: check before you write

Before writing a new function, grep for the same *shape*. If it exists, use it.
If it exists twice, consolidate before adding a third.

This repo keeps relearning it. A JSON-decode-with-fallback was inlined at every
call site that needed it; a session-cookie helper was copied into each handler
test; `Title/Active/CurrentUser/Flash` was restated in every page struct until
`PageData` absorbed it (and `Base` absorbed the per-handler dependencies); and `NavCounts` existed twice — once in `store`, once in
`handler` — with a hand-written field-by-field copy between them that would
silently drop any field added later. That last one was committed one file away
from a comment arguing against exactly it.

The signal is duplicated *shape*, not duplicated text.

---

## 4. Go rules

**Dependencies — only these six.** They are the direct block in `go.mod`;
everything else there is transitive. Adding a seventh is a discussion. One more
stands in that block for tests only (owner, 2026-12-24): `modernc.org/libc`, which
`internal/dbfail` needs for a disk that is slow, and which the driver brings along
anyway. Nothing of the program imports it.

```
github.com/go-chi/chi/v5
modernc.org/sqlite               (pure Go — the build is CGO_ENABLED=0)
golang.org/x/crypto
github.com/google/uuid
github.com/modelcontextprotocol/go-sdk
github.com/stripe/stripe-go       (in internal/stripepay alone)
```

The fifth was a discussion, and this paragraph is its record. (`internal/ownermcp`, the tools of the
agent that runs the hosted service, is built on it too.) The MCP server in
`internal/mcpserver` speaks a versioned wire protocol to third-party clients, so
the alternative was owning a JSON-RPC and Streamable-HTTP implementation whose
correctness is judged by someone else's clients against a spec that revises on
its own schedule. That is the one shape of problem where a dependency is worth
more than it costs: the protocol is not ours, and being subtly wrong about it is
invisible here and visible to every user.

It costs more than it looks. The `mcp` package pulls `jsonschema-go`,
`uritemplate/v3`, `x/oauth2`, `x/sync`, `x/time` and `segmentio/encoding`, and
the `auth` package adds `golang-jwt/v5` via `oauthex` — so one direct
dependency became seven transitive ones. All are pure Go, so `CGO_ENABLED=0`
still holds and the binary is still one file with no runtime dependency, which
was the constraint this rule exists to protect. Nothing else in the project may
import it: it is reached only through `internal/mcpserver`.

The sixth is Stripe's own library (owner, 2026-12-24, decision record 0007): this
is money, and the protocol is not ours. It adds about 2.5 MB to the program.
Only `internal/stripepay` imports it.

**Errors.** Wrap with context: `fmt.Errorf("descriptive context: %w", err)`.
Never `_` an error on a path where the result is shown to someone — a discarded
count renders as `0`, which is a claim, not an absence.

**If you cannot store it, do not report success.** Any path that claims to have
kept data safe must fail loudly when it has not. A held submission whose write
failed once returned 302 and a success page, destroying the submission inside the
feature built to stop exactly that.

**Log-and-continue needs an aggregate signal.** Degrading one panel to zero is
reasonable; degrading nine independently renders a broken database as a page
reading `0` everywhere, indistinguishable from a fresh install. If a page can
degrade, it must be able to say that it did — see `PageData.Degraded`.

**Error messages must not point away from the truth.** `RestoreSubmission` once
reported "could not be restored" for a submission that *was* restored, sending
the operator to search the wrong screen. An inaccurate message is worse than a
generic one.

**Panics.** Only at startup, and only for something a running process cannot
fix: in `config` for a missing required env var **and for a malformed integer
one** (`envOrInt` — a bad `BROADCAST_MAX_ATTEMPTS` or `SPAM_THRESHOLD` is a
refusal to start, not a fallback), and in the leaf constructors
(`ratelimit.NewLimiter`, `ratelimit.NewLoginGuard`, `screen.New`) on a
programmer-error argument. Never during a request. `screen.New` is the reachable
one — it panics via the tracker it constructs, which is itself sealed.

**Goroutines.** Begin anything outliving a request through `underway.Work`, so
that a stop waits for it (`TestEverythingInTheBackgroundIsCounted`). It runs it
through `safe.Do`, which recovers and logs — a `recover()` only catches panics in its *own* goroutine, so
an unguarded worker takes the whole process down with it. Wrap a background
*loop* per iteration rather than per goroutine, so one bad tick costs one tick.

Two caveats learned the hard way. Recovering is not enough on its own: the
broadcaster's loop read the recovered iteration's zero values as "the queue is
empty" and retried the same poisoned row forever, so a guarded loop must still
surface the panic to its own control flow. And "every goroutine is guarded" is a
claim to check, not to assert — `grep 'go func'` found two loops in `ratelimit`
that this rule had already been claiming for a round.

**Time.** Inject the clock where behaviour depends on it — `func() time.Time` as
`ratelimit.NewLimiter` takes, a `now` parameter as `ageSince` takes, or a
precomputed cutoff as `PurgeHeldOlderThan` takes — so tests never sleep. Waiting
on a timeout to prove an *absence* is a sleep in disguise and passes for the
wrong reason under load.

**Determinism.** Go randomises map iteration. Anything whose order is
observable — rendered output, a returned slice, a test assertion — sorts first.
The content scorer sorts field names for this reason, so `Verdict.Signals`
arrives in a stable order.

**Prefer a defined type over a documented string set.** `screen.Check` is a type
because its documented list of valid values went stale inside the very PR that
wrote it. (It was called `spam.Rule` then. It is `Check` now precisely because
`screen.Rule` — the operator's allow/block rule — is a different thing, and one
package cannot own two `Rule`s. Do not apply this paragraph to `screen.Rule`.)

The type alone buys less than it looks. Go does not exhaustiveness-check a map
literal keyed by a named type, or a switch over one, so a new constant with no
display entry compiles cleanly and `go vet` is silent — the blank icon the type
was supposed to prevent. What closes it is `screen.AllChecks` next to the constants,
ranged by the coverage test, plus a test that derives the constant list from the
package's own AST so the slice cannot fall behind either. A guarantee like this
has to be built; naming the type is only the first half.

**In a switch over a closed value set, the safe outcome is never `default`.**
Name every case and let the default deny, log, or skip. Written from three
instances on one branch: a validator whose `default` was the *accepting* branch,
a rules screen that filed an unrecognised kind under "Blocked" while the matcher
ignored it, and a matcher that fell through to "no match" — which for a block
rule is fail-open. The enumerated cases get handled; the remainder silently takes
whichever path was written last.

**Close the mechanism, not the reported instance.** A review names an example; fix
the general form. This branch had the same filter bypass found open in three
consecutive rounds because each fix addressed the layer that was reported — scan
every field, then the field *name*, then the field *value* — and each regression
test enumerated that layer's variants. Before committing a fix, ask what layer
sits beneath the one you just closed, and write the test as a property rather
than as the list of cases you happened to think of.

**Never hand-count in a comment.** "these five handlers", "thirteen structs",
"sixteen call sites" — every such count in this repo has been wrong on arrival,
including one that survived the commit which fixed the others. Say "every
handler".

**Formatting.** `gofmt` and `go vet` must be clean. `gofmt` catches things the
compiler will not: after the module rename, every import block needed regrouping
and `go build` was perfectly happy.

---

## 5. Data and SQLite

**Schema.** `CREATE TABLE IF NOT EXISTS` in the `schema` constant of `store`, or
`peopleSchema` of `access`; column additions in `runAlterMigrations` or
`access.Migrate`, the main database's in `internal/service/schema.go` or, for its
people, `access.MigrateShared`, all through `dbconn.Alter`, which swallows only
`"duplicate column"`. **A new column goes in both** — the CREATE TABLE for fresh databases, the ALTER for
existing ones. An index over a newly-ALTERed column must run *after* the ALTER
pass, not in `schema`.

**Two kinds of file.** An organization's database carries a number in `PRAGMA
application_id`, set before its first table, and an install's never gets one:
`store.OpenWork` refuses an install's file, and `store.New`, `store.Open` and a
restore refuse one with a number.

**What waits is left out of every read.** In an organization's database a message
over the limit of its month has `is_held = 2`, and such a sign-up a `waits_until`.
A statement that asks for `is_held = 0` or `1` does not find the message. Any
other one, by id or counting all, and every one on `waitlist_entries` but those of
`internal/store/waiting.go`, takes `arrived` or `onList` from that file
(`TestWhatWaitsIsLeftOutByEveryRead`, `TestWhatWaitsCanNotBeReachedByItsID`).
Two counts take in what waits, on purpose. A position on a waitlist counts all
who signed up before, so that each keeps the number they were told (ORG-D3).
The search index's own count (`syncSearchIndex`) is held against every row of
`submissions`, as the index has them all.

**The shapes of a query are in `internal/dbconn/rows.go`.** `All` reads many rows,
or none where one can't be read. `Write` does several statements as one write.
`Changed` and `Reached` say what a statement reached. A loop over
`rows.Next()` or a `Begin` of its own is only for what none of them can do.

**Placeholders.** `?` always; never build SQL by concatenation. A list goes in as one
value: `"… WHERE form_id = ? AND id"+dbconn.InList`, bound to `dbconn.List(ids)`.
Scope it by owner, as here, so a foreign id cannot reach another form's rows.

**Bound parameters cap at 32766.** That is why a list is one value and not a `?`
for each. A statement over everything there is stays set-based and names no ids:
"Empty quarantine" once enumerated every id, and failed on exactly the queue large
enough to need emptying — see `ClearShownHeld`.

**Timestamps.** Always `dbconn.Timestamp(t)`. Handing a `time.Time` to the driver
stringifies it with an offset (`"2026-09-09T17:22:49-07:00"`, or `"… +0000 UTC"`
depending on the value), which `date()` cannot parse; and since these columns are
TEXT, a range comparison against a differently-formatted value is a string
comparison that is silently meaningless. The helper folds in the `.UTC()`
unconditionally, because four call sites were correct only by tracing the value
back to a `time.Now().UTC()` a few lines up.

**Ordering.** `ORDER BY created_at` alone is not stable — submissions arriving in
the same second tie, and tied rows can come back in a different order per query,
so a `LIMIT/OFFSET` page can repeat or skip a row. Always tie-break:
`ORDER BY created_at DESC, id`.

**Reads populate the whole struct.** A query selecting a subset of a type's
columns returns a value whose other fields are silently zero. That shipped a
screen reading `score 0` beside a breakdown summing to 11. Use the shared column
list and scan helper.

**In-memory tests.** `store.New(":memory:")` caps the pool at one connection;
every additional connection to an in-memory database gets its own empty one.

**Search.** FTS5 external-content index over `submissions.data`, synced by
triggers. `COUNT(*)` on that table counts the **content** table, not the index —
use `submissions_fts_docsize` for staleness. All user input goes through
`ftsQuery` before `MATCH`: raw input is a syntax error, not a no-match. Guard
both directions — over-sanitising silently breaks search for `O'Brien` and
`order_id`.

---

## 6. HTTP, handlers and the frontend

**Handlers** embed `handler.Base`. Build page state with
`Shell(w, r, title, active)` — on a path that renders, since it consumes the
flash cookie — and render with `Render`.

**Every address of the app is written behind the root of its organization.**
`Root` is empty on a self-hosted install and `/o/<org>` on hosted, made by
`urlsafe.Root` alone and never from anything a request brought. In a template it is
`{{$.Root}}/admin/…`, or `(print $.Root "/admin/…")` for a part, and a part given a
`dict` is given `Root` in it; in Go, `x.Root + "/admin/…"`. A script writes no
address: it takes one from the page. A notice is left with `Base.tell`, so that it
shows in its own organization. `root_guard_test.go` finds an address written any
other way; the patterns in `routes.go` and lines of the log are free.

**Mutations are POST-only**, inside the `auth.RequireAuth` group. There is no
CSRF token. On an install the session cookie is `SameSite=Lax` and that is the
whole defence. The hosted service also refuses every POST that a browser says
another site's page sent (`fromItsOwnPages` in `hosted.go`); a new address that
other sites or programs post to is named in `sentByOthers`.

**A password is counted before it is compared** (`LoginGuard.Try`,
`handler.PasswordTries`), and the try is taken back when it was not wrong.
The one exception is the OAuth consent form, which hands a credential to a third
party: it carries a signature over the request it approves and the operator it
was shown to (`oauth.ConsentSigner`), so a forged or replayed post approves
nothing. A new form that grants access to something outside Formward gets the
same treatment.

**A permissive rule matches a canonical field; a restrictive rule may scan
everything.** Submitters choose their own field names. An allow rule that
scanned every field turned any *mention* of an allowlisted address into a
skeleton key — append one junk field and skip the blocklist and all scoring.
Block rules still scan everything, because a spammer will not helpfully put
their address in the field we check.

**And "canonical" has to be canonical.** The first fix restricted allow rules to
fields *named* `email`, case-insensitively, which left the hole open: HTTP field
names are case-sensitive, so `email` and `Email` are two fields one submission
can carry at once. What a field `email` says has a single definition, sealed inside
`internal/screen`, reached by the submit handler through `screen.SenderOK`, and it
returns three states — none, one, ambiguous. Ambiguous stays unresolved: every tie-break has a side the attacker
can land on, so two claimants means we do not know who sent this, and a
permissive rule never fires on a guess. Where a message has no such field, an
allow rule goes by the field that `fields.Rules.Address` finds, which the handler
hands to `screen`: the first of the kind Email in the form's chosen list, and
nobody where that is empty or there twice.

The general form, which is the part worth carrying to the next fix: **closing a
hole means closing the mechanism, not the reported instance.** The report said
"any junk field"; the mechanism was "what counts as the sender field", and only
the first was fixed. The regression test enumerated the reported case, so it
passed against code that was still wide open.

**Treat `X-Forwarded-For` as attacker-controlled unless a proxy you control
overwrites it.** `ExtractIP` trusts it unconditionally, which is correct only
behind such a proxy — and Formward is designed to sit behind one. Fine for
rate-limiting and logging either way.

The consequence to hold onto: an IP or CIDR **allow** rule turns that trust into
a scoring bypass, since one header then skips the block list and all scoring.
That is a recorded accepted risk (see `SECURITY.md`), not an oversight —
but do not add a *new* decision that reads this header, and prefer email or
domain allow rules, which match the validated sender field instead.

**Limits and headers.** `http.MaxBytesReader` 64KB, but for the addresses in
`readsItsOwnBody`: backup import (100MB), `/mcp` (1MB), and a form or waitlist,
where a post with files may be 10MB (the files are read past, never kept) and
its text 64KB (`readPost`). The CSP is
`default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'`
— note there is no `font-src`, so it falls back to `default-src 'self'` and
**anything fetched from a CDN is blocked by our own header.** Vendor it.

**Never block the response on email or a webhook.** Both go in a goroutine. And
whatever a path withholds, the path that reverses it must deliver *all* of —
restoring a held submission sends the email *and* the webhook.

**Templates.** `base.html` is parsed once and cloned per page; each page defines
`{{define "content"}}`. A bare page (sign-in, thank-you, 404, 500, approving an
app) is a document of its own between `{{template "bare-start" …}}` and
`{{template "bare-end"}}`. The ready-made form (`public_form.html`) is one that stands
in a frame on other sites: it alone loads `static/form.css` and `static/form.js`,
carries only the icons it shows, and `static/embed.js`, served at `/embed.js`, is the
script that other sites load. A new page joins **two** lists: `handler.Pages`
(`internal/handler/pages.go`, read by `pages.go` and by the tests) and the test
data in `internal/handler` (`populatedPageData`, or `standalonePageData` for a
bare page). `TestRealTemplatesCoverEveryPage` walks the directory and catches a
page missing from the list; the execution test catches a missing fixture. A
missing thing is answered with `Base.NotFound`. Every page and every piece for
the side panel is run in one place (`internal/handler/page.go`: `Base.Render`,
`show` for a bare page, `send` for a piece), into a buffer first, so a broken
one gives the "Something went wrong" page. Icons come from the `{{template "icons"}}` sprite — regenerate with
`scripts/build-icons.sh`, never hand-write an inline `<svg>` path.

**Shared parts.** A screen is built from the parts in `templates/parts.html`
(`page-head`, `notice`, `empty`, `field`, `person`, `number`, `code`, `pager`,
`message-fields`, `reasons`, `field-tick`, `plan-has`, `plan-head`, `extra-rows`, `extras-box`, `stops`, `question`, `styles`, `step`, `step-kind`, `connection`, `run-for`, `settings-tabs`, `made-with`, `head` (how every document begins), `bare-start`/`bare-end`, `web-start`/`web-end` (the frame of every page of the website of the hosted service, with `static/website.css`), `pay-shut`, `card-note`, `cost-unknown`, `change-waits`; `dict` passes them their values), the part
classes (`card`, `list`, `btn`, `tag`, `message`, `side-panel`, `bar`, `tabs`, `when`,
`lines`)
and the layout classes `stack`, `cluster` and `split`. When two things could be
one part, they are one. A screen that needs a part that is not there is a design
question, not a new class. A list that a person puts in order is a `lines
lines-sorted` with its buttons in the page (`forms_sorted.go`, `static/sorted.js`): it works by
keyboard and without a script, and the script adds dragging.

**A form's settings are sections** (`handler.FormSections`), each with its own
address and its own save, which writes its own columns alone.

`static/app.css` has four sections, in this order: **Tokens** (the only place a
colour is written; light and dark follow `prefers-color-scheme`, and a ready-made
form set to one of them by its owner keeps it, so the dark tokens stand twice), **Layout**,
**Parts** (each rule starts with a part class) and **Pages** (only what a page
not yet on the parts still needs; it shrinks as pages move, and no rule stays
that nothing uses). `look_test.go` checks all of this, and holds the list of
pages not yet moved, each with the task that moves it.

**No fixed inline styles** in a moved template or a part: `style=` is only for a
value the server worked out, such as a bar's width. Pages not yet moved still
carry inline layout until their task. A script writes no style beyond such a
value; it sets a class.

**One question box.** A form or button with `data-confirm` is asked through
`question`, and through the browser's own box where that cannot be shown, or
where a script can't send the form again.

**CSS and JS** are embedded under `//go:embed static/*` and served from
`/static/` with a content hash, so they can be cached hard. **No `<style>` block
in any template** — tokens living in two places is how `login.html` drifted from
the admin. `static/app.js` is plain delegated vanilla JS
with no build step, and everything in it is an *enhancement*: every feature is a
real link or form post that works server-rendered.

**`fetch` follows redirects.** An expired session answering a fragment request
with a 302 to `/admin/login` returns 200, so `r.ok` is true and the login page
lands inside a drawer where no close control exists. `RequireAuth` returns 401
for `X-Fragment`; clients also check `r.redirected`.

**Assume a non-secure origin.** `navigator.clipboard` is undefined on plain http
except localhost, which this project supports. A silently-swallowed clipboard
call leaves a button labelled "Copy" doing nothing at all.

---

## 7. Testing

```
1  Write the test file before the implementation file
2  Run go test to confirm it FAILS before implementing
3  Write the minimum implementation to make it pass
4  Every exported function has at least one test
5  Every error path has a test
6  Table-driven tests for multiple input cases
7  t.Parallel() in every test that does not share mutable state
8  go test -race must pass
9  No time.Sleep — inject time instead
10 foo_test.go beside foo.go
```

**Assert the behaviour, not its absence.** A test checking only that a row is
missing from the inbox passes whether the submission was quarantined *or*
destroyed. Eight tests here did exactly that. Ask of every assertion: what
regression would still slip past this?

**Verify the test fails first.** Not as ceremony — as proof it tests anything.
The template-execution test was written to catch a renamed field, and did not:
zero-valued structs skip every `{{if}}` and `{{range}}` body, so most of the
template never ran. Fixtures must be populated enough to take each branch.

**Prove a fix with the reproduction.** For a bug found in review, reproduce it
first, then show the reproduction flipping.

**A guard nobody has watched fail is not a guard.** Structural tests — the AST
scans, the wiring checks — pass in two different worlds: the property holds, or
the matcher has stopped matching. A count floor tells the two apart only when the
floor is right; it measures how many nodes were visited, so it is blind to a
predicate that has quietly died. On this repo one scan reported "inspected 47
structs" while being unable to see an aliased import, and an earlier one
inspected *zero* queries because it looked for string literals when every query
is a concatenation.

So: express the predicate as a function, give it fixtures that must trip it and
fixtures that must not, and run them — `internal/astcheck` has the harness. A
guard that waits for a name of the program also asks `astcheck.Declared` for it:
after a rename its fixtures still pass, and it sees nothing. Then break the
production code deliberately and watch the named test fail with the right message
before you commit. Every guard on this branch that skipped that
step turned out hollow; every one that did it caught a real regression later.

**Characterise what you depend on, not just what you wrote.** A test that pins
an assumption about SQLite or the filesystem is worth as much as one that pins
our own behaviour, because the sealed packages are exactly the ones whose
correctness rests entirely outside them. `PRAGMA wal_checkpoint` reports
contention as a *row value* with a nil error; a `DELETE` leaves the bytes in the
file; opening a missing SQLite file creates it. Each of those was assumed
wrongly here, in reviewed and committed code, and each is four lines to pin —
see `internal/backup/stripping_test.go`. Isolation bounds what can be wrong
*together*; it does nothing about what you have to get right *alone*.

**Pages are checked in a real browser.** `make e2e` builds the program, starts it
on an empty folder of its own and runs `e2e/` in Chromium; it needs Node, which
the product never does. `make e2e-changed BASE=<ref>` runs what a branch needs,
and `E2E_ARGS` goes to Playwright (`make e2e E2E_ARGS=pages.spec.ts`). A new
page or state goes in the list in `e2e/support/pages.ts`, with `seed` making
whatever it shows. A spec takes `test` from `e2e/support/test.ts`, which fails it
on a console error or a file that does not load.

---

## 8. Project layout

```
main.go routes.go        wiring only: the start, the route table,
router.go mcp.go         what stands before every route, /mcp,
pages.go stop.go         the embedded files and the stop
hosted.go                the front door of the hosted service
internal/
  config/                env → Config, and where the data file is
  cli/                   the user, token and backup commands; plan and org of the
                         hosted service
  sqlfile/               a database's files, their names and SQLite addresses
  dbconn/                opening a database, its queue of writers, a restore's copy
  access/                people, sessions, tokens, connected apps: their SQL
  store/                 forms, messages, waitlists: their SQL; a data file whole
  service/               the hosted service's main database: organizations, members,
                         invites, plans: their SQL
  orgs/                  the databases of the organizations: opened, kept, closed
  hosted/                the hosted service's own pages (sign up, verify, reset, another
                         email, their letters) and an organization's limits
  takeout/               everything of an organization as one zip
  website/               the website of the hosted service
  usage/                 what the hosted service tells OpenPanel of visits and steps
  weekly/                what an install tells once a week, where its owner turned that on
  plan/                  what a plan of the hosted service allows
  pay/                   the words of paying: what is sold, bought and paid
  stripepay/             the calls to Stripe and its news; stripetest/ is a
                         Stripe for tests, used by tests only
  roles/                 what each role may do in an organization
  auth/ flash/           sessions, one-time messages
  screen/                the hold/accept decision; implementation sealed
                         under screen/internal/{addr,rules,score,repeat}
  ratelimit/             per-IP token bucket, in-process
  mail/ webhook/ backup/ broadcaster/
  reach/                 the guard of an address that somebody typed
  twenty/                the calls to Twenty; twentytest/ is a Twenty for tests,
                         used by tests only
  letter/                the layout of every email, styled and as plain text
  sender/                who wrote a submission, its text, and the cut for a list
  fields/                what a form accepts of a message, a pure rule
  tags/                  what a tag on a message may be, a pure rule
  setup/                 the rules for setting up a form, for the pages and the agent
  safe/                  run a func without letting a panic escape
  underway/              what goes on in the background, counted for a stop
  astcheck/ oldname/     tooling, used by tests only: the harness for the
  dirstate/ postbox/     structural guards, the search for the old name, what a
  dbfail/                folder holds, a mail server that keeps what it gets,
                         and a database that refuses queries or is busy
  ownprocess/            tooling, used by tests only: a test in a process of its own
  ownnet/                tooling, used by tests only: a network in memory, with the names,
                         servers and connections of one test
  leadsto/               tooling, used by tests only: where a browser goes that is sent on
  handler/               HTTP
skills/                  the three ready-made skills for a person's own agent, built in
e2e/                     the browser tests. support/agentruns/ tries the ready-made skills
                         with a real agent on a throwaway install, and the tools of
                         internal/ownermcp on a throwaway service, by hand and never by
                         CI: `go run ./e2e/support/agentruns/run -keep <folder>`
testdata/upgrade/        what 1.3.0 and 1.1.0 left behind, and the script that made it
templates/               html/template, embedded
static/                  app.css, app.js, fonts — embedded
docs/                    index.html (GitHub Pages), design/specs/, screenshots/
planning/                how the next version is planned and built
scripts/                 build-icons.sh, changelog.sh, go-test.sh, go-part.sh, test-log.sh, cover.sh
.claude/                 the workflow: skills, agents, hooks, gates
```

---

## 9. Git

```
feat:     add store package with user and form CRUD
fix:      handle empty redirect URL in submit handler
test:     add table-driven tests for config loading
refactor: replace HMAC auth with DB-backed sessions
docs:     add README with deployment guide
chore:    add Makefile with test and build targets
```

A task's commits are titled `phase-N/T<n>: <what>` instead. On a pull request
to `main`, a title starting `feat!` makes the release a major version, `feat` a
minor one, and anything else a patch.

One concern per commit. A mechanical repo-wide change — a rename, a formatting
pass — goes in its own commit so the substantive diff stays readable.
