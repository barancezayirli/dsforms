# Phase 1 · Groundwork — report

Status: Finished. Written by the lead, 2026-12-22.

## In short

DSForms is now Formward: the new name, the new look on every page and email, and an upgrade that keeps
everything an install has. On the way, what already existed got tests, and what those tests found was mended.

## 1. Scope

- Range: `906469c..f93d201` on `feature/phase-1`. Plan: `planning/specs/groundwork.md`,
  `planning/designs/phase-1-groundwork.md`, `planning/epics/phase-1-groundwork.md`.
- 18 tasks, 7 fixes that came up on the way, and 3 rounds of fixes from the phase's end.

| Task | What it brought |
|---|---|
| T1, T2 | Fast tests, and browser tests with an accessibility check on every page |
| T3 | The name Formward, everywhere but where an install depends on the old one |
| T4, T5 | One file per subject; one small set of shared parts, the menu, signing in |
| T6, T8, T12 | The data of an old install is found, proven with real 1.3.0 and 1.1.0 data; both image names; the upgrade guide |
| T7, T9, T11, T13 | Overview and forms; inbox, message, search; quarantine and rules; waitlists, people, tokens, backups |
| T10 | The emails |
| T14, T17, T18 | What a visitor sees when a message isn't taken; forms sent as multipart; fewer ordinary names held |
| T15 | A minimum of test coverage for each package, checked on GitHub |
| T16 | Every page at every width, by keyboard, and without a script |
| F1, F2, F4 | Exports as text; signing in beside a change of password; dots and quotes in addresses |
| F3, F6 | Many visitors at once wait their turn; a restore is one write, whole or not at all |
| F5, F7 | Tests that finish in time on GitHub; a stop finishes what is under way |
| The end's fixes | An agent sees that a form has a webhook, not its address; other capitals are one person on a waitlist; the daily summary goes out at 8:00 |

Which criterion each task closed is in the epic, with its tests in `planning/progress/phase-1/`.

## 2. Trace and gaps

`wf trace --phase 1`: every requirement has a task and tests. Two readers compared the result with the design,
the spec and the technical design; a third looked for code that exists twice.

- **Left as it is, on purpose:** the parts of a row's delete button (three rows need three different things around it) and the two kinds of
  bar (one counts to a limit, one to a total) stay apart; the rules page keeps its own inputs. Building without Docker
  still makes a file named as you choose, so an old `./dsforms` stays until you remove it.
- **Mended:** the Overview says that "By form" counts all time; the empty inbox says what to do next; the guides
  name what an owner notices after the upgrade, and nginx's limit for uploads; repeated code has one place.
- `webhook` now uses `sender`, as `mail` does: who wrote and how a list is cut is decided in one place
  (`AGENTS.md` §3 says so).

## 3. The review

A review of the whole range, beside one for each task: no critical finding was left. Its important findings, and those of the two readers, went into three rounds of fixes, each with its tests first:

- **What a stop, a restore or a chat notice could still do wrong:** an email that was going out when a backup was made
  is never sent twice after a restore; Slack and Discord show what a visitor typed as typed.
- **What was written twice** has one place, and a name made of blanks is no name for an app, a token or a letter.
- **What testing by hand and the pictures showed:** see §5.

## 4. The full gate

At f93d201, on the computer it was built on: all six passed. The last two are every Go test with the check for data races, and every browser test in Chromium with
the accessibility check. The merge into `release/formward` has the same program, so only its documents were checked again. GitHub runs the same and checks the
minimum of test coverage for each package. Both results are in `planning/progress/phase-1.md`.

## 5. By hand

Two testers went through all 52 criteria in the running program, on 8efc910: 46 passed. Records and pictures:
`planning/qa/phase-1/round/`.

- **Four failed, each in a small way. Three are mended:** no line said that a form was made or deleted (AC49); the bar of a
  waitlist email was missing once it was done (AC27); one odd word in two fields counted twice as spam (AC52). The fourth
  stays: "And 14 more fields" stands above the button of an email and not below it (AC36), with the fields it speaks of.
- **Two could be checked only in part:** one state of the waitlist page can't be brought about in a running program
  (AC20), and "a restore failed and was put back" no longer exists, because a restore is one write now (AC28).
- **Every screen beside its design**, at two widths, light and dark: ten small points. Seven are mended, for example
  "4,812" with its comma, long form names cut after two lines, and the block rule in one row. Three stay, with a
  reason: "This week" on a waitlist is on no feature list, and two are how an email wraps.
- **Firefox:** 626 of 685 browser tests pass there. The rest are differences of the browser or of the tests, but one:
  a marked row had square corners. Mended. "Copy" and the emails were not checked in it.
- **WebKit** (the engine of Safari): one page for each template. For a file of 20 MB it shows the right page and goes on
  loading; the message is refused either way.
- **Once more after the last fixes,** at f93d201, by the lead: a form made and one deleted say so; the bar is there at 0%
  and at 100%; the odd word in two fields is not held, a robot's message is; 40 sign-ups at once in two spellings give one
  person and one email; an agent finds no webhook address; the log names the time zone, and one that is misspelled.

## 6. Decisions I made myself

The full lists are in `planning/progress/phase-1/*-decisions.md` and the defaults (D4 to D29) in the spec. These
are the ones you would notice:

**Upgrading**
- The app refuses to start, and says why, when it isn't sure which data file is the right one. It never starts
  empty beside old data.
- The guide starts the new container beside the old one. Nothing is removed before you have seen your messages.
- Everyone signs in once more after the upgrade.
- Images are published only from a version tag.

**Messages and spam**
- A message is safe on the disk before the visitor is told "ok". In a rush, each waits its turn, 30 seconds at most.
- The message is the field "message", else "body", else "content". The sender is the name, else the email, else what
  they filled in. Pages, emails and chat notices use the same rule.
- "Empty quarantine" deletes what was held when you opened the page. What came later stays.
- After "Not spam" or "Delete" the next message opens.

**Emails and chat**
- What a visitor typed is shown as they typed it: no link, no formatting, no mention.
- An email that was handed over and not confirmed isn't sent again. After a restore, emails that were waiting count
  as failed, with the reason, so that nobody gets one twice.
- With a login set, an email goes out only after the mail server accepted it.
- For Discord and Slack, an address that answers "moved" counts as failed, because the message never arrives.

**Pages**
- A number that can't be read is a dash, never 0.
- Without JavaScript a delete isn't asked about, as before.
- A form's settings keep two columns until the features for the other sections exist.
- On a phone, a row of a list has no delete button of its own: tick it, or open it.

**How I worked**
- T14, T17 and T18 were added after your answers; F1 to F7 are faults found on the way, most of them older than this
  phase.
- A restore was first built by moving files (F3), then again as one write (F6), because the first way needed a rule
  for every step that could fail.
- GitHub's runs were red for a while before I looked (F5). The workflow now says to look after each merge.

- Your decisions of 2026-12-22 on a webhook's address and on capitals are built. The daily summary's fixed hour is
  mine: before, it went out 24 hours after the last start, so a restart could skip it.
- A test author saw four failed runs of one package that nobody could bring about again in 65 runs. The likely cause
  is a copy that was broken on purpose at that time; this is not proven.

## 7. Questions for the owner

None that blocks anything. One small one:

- `formward token create` accepts a token without a name; the page refuses it. My pick: refuse it in the command too, as a
  small part of phase 2's work on tokens (T11).

One thing you may want to know:

- A website that sends a form from its own script and asks for JSON gets no answer it can read, because the reply lacks
  the header browsers want. That is as in 1.3.0; phase 5 ("one change to come from Formspree") needs it.

## 8. Only you can do

- Look once at a real Slack and a real Discord channel with "Test webhook": this was built from their official
  documents and tried against a stand-in.
- In Dokploy, set the time a container gets to stop to 20 seconds, at the release.
- At the release: make the new image public, and check that both image names show the same fingerprint.
- Behind nginx: `client_max_body_size 100m;` (`docs/deployment.md`).
- Merge to `main` when all phases are ready. Nothing of this phase is released before that.
