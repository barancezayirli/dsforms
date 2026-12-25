# Phase 2 · Organizations and plans — report

Status: final, 2026-12-24. Written by the lead.

## In short

One running Formward can now serve many customers. A person signs up, makes an organization, invites others, and each
organization has its own forms, people, tokens and limits, in a database of its own. A self-hosted install has none
of this and works as before, without a limit.

## 1. Scope

- Range: `7cad40b..78c308fe` on `feature/phase-2`. Plan: `planning/specs/organizations.md`,
  `planning/designs/phase-2-organizations.md`, `planning/epics/phase-2-organizations.md`.
- 17 tasks, the fixes that came up on the way, and the rounds of fixes from the phase's end.

| Task | What it brought |
|---|---|
| T1, T2 | Accounts apart from messages; every page knows which organization it belongs to |
| T3, T4 | The main database; plans and exceptions, set by command |
| T5, T15 | The front door: each address leads to one organization, and no way leads to another |
| T6 | A webhook of a customer never reaches the service's own network |
| T7, T14 | Signing up, signing in, new passwords; the emails about accounts, invites and limits |
| T8, T9 | Owners, admins and members; organizations and invites |
| T10, T12 | Counting, messages that wait above the limit, and the page that shows it |
| T11 | An agent or app belongs to one organization |
| T13 | The nightly round, sending, and a backup of everything; one organization can be put back alone |
| T16 | Every new page at every width, by keyboard and without a script |
| T17 | An address outside of the organization gets new messages only after it said yes |
| The end's fixes | What one organization does costs no other anything; what a person reads and where it leads; one place for what existed twice |

Which criterion each task closed is in the epic, with its tests in `planning/progress/phase-2/`.

## 2. Trace and gaps

`wf trace --phase 2`: every requirement, criterion and task is named, and none is without a test. Two readers compared the result with the design, the spec and the technical design, one of
them for code that exists twice; a third opened every state that was built.

- **No way from one organization to another was found,** by the tests over every route, every tool and all that is sent by itself, nor by
  any reader.
- **What existed twice has one place:** about 500 lines fewer, and what nothing called is gone.
- **Kept on purpose:** the loops that build a map from rows, and one question about an email that leaves out an account of its own.

## 3. The review

Each task had a strict review; the whole range had one more. Every finding was mended, its test first. The ones that mattered most:

- Many slow senders to one organization could have kept visitors of the others waiting. Each organization has its own bounds now.
- A large restore held up signing in for everybody. It doesn't any more: 300,000 messages back in 30 s, another customer's sign-in half a second at most.
- An action in an invite could have acted on the invite opened last.
- A lost message was possible for a moment in one of the mends themselves. The second look found it before it was merged.
- T17: somebody with an address that a member had before got emails without a yes.

## 4. The full gate

On 78c308fe, both green:

- **Here** (`run-gates.sh --full`): every Go test with `-race`, lint, format, and 905 browser tests in Chromium.
- **GitHub**: every job of the same commit.
- **Coverage:** every package is over its minimum: 90% for what is sensitive, 80% for the rest.

It took three runs. The first had one package at 89.1% of its 90%: its tests stood in another package, and now stand beside the code as well.
The second had one red test, about an upload that waits for its turn. It was made to fail on purpose: the program was right, and the test
gave this computer half a second for something that should always go well. No test of a time limit does that any more.

## 5. By hand

Two walkthroughs in the running program and a look at every screen, at c411be17 and 5f42dc36. Records and pictures: `planning/qa/phase-2/round/`.

| Part | Criteria | Result |
|---|---|---|
| A: people, organizations, roles, agents | AC1 to AC15, AC34 to AC36 | 17 of 18 |
| B: plans, limits, webhooks, backups, an install of 1.3.0 upgraded | AC16 to AC31 | 16 of 16 |
| Screens: 128 states beside their drawings, light and dark, phone and computer; the emails | AC32, AC33 | 2 of 2 |

- **The one that failed, AC9, stays as it is.** By its words, every action with an id of another organization answers "not found". Removing a
  member, taking an invite back and leaving say "done" instead, and letting in or deleting a held message says that it is no longer there:
  the answers for a button pressed twice, and for an id that never was. Nothing changes and nothing is told. It is written beside E1 in the technical design; question 1.
- **Nine small things were mended after it**, their tests first (`fix/walkthrough`): the email to an address outside of
  the organization has no link it can't open; a wrong password keeps the email that was typed (hosted); messages that are deleted soon say so in the
  title, and the reason comes first; an exception that ended is listed as ended; no name makes an email wider than a phone; "Leave" is never cut off;
  the distance above the icon on small pages; the last words of one email.
- **Kept, though drawn otherwise:** the messages that wait stand above the inbox and not on a page of their own, so that the inbox stays in
  reach; an old invite says that it "no longer works", which is also true of one that was used or taken back; whoever loses the last free form
  to a colleague while typing keeps what was typed.
- **Not checked:** Firefox does not start on the lead's computer. No real mail program and no screen reader was used; the emails were looked
  at in a browser. That an email's link ends after 24 hours or 7 days was tried by moving its stored end, not by waiting.
- An agent has no tool that makes a form or invites somebody, so the half of AC18 about agents has nothing to refuse yet.

What the lead tried in the built program, task by task, is in `planning/progress/phase-2.md`. For example: 24,436 messages to 1,200
organizations at once, none lost and none twice; 100 messages at once on a plan with room for 20; a kill in the middle of a restore, 24 times.

## 6. Decisions I made myself

The defaults are marked in the spec. These are the ones you would notice:

**People**
- Sign-up and "forgot password" never tell whether an address has an account.
- A link in an email acts only after a click on a button, so that a mail program that opens links does nothing.
- Whoever leaves or is removed gets none of the organization's emails from that moment, also after a restore.
- A change to an email address that is taken tells its owner, and the page says nothing of it.
- An organization, and a person, can send 20 invites a day.
- The last owner can't leave.

**Messages and limits**
- A visitor always sees "thank you", also above the limit. The message waits for its days, and comes in when there is room.
- A new month doesn't let in what waits; a bigger plan does.
- A waitlist's sign-ups count as messages. How many waitlists there are is not limited.
- After more than eight days off, the first nightly round deletes nothing.
- If the plan can't be read, a message is stored and nobody is turned away.

**Emails (T17)**
- Messages from before the yes are never emailed, also when they come in later. They are in the inbox.
- The link works for 7 days, once. The days' counts are those of the invites.
- No page promises an email that will not go.
- Whoever reloads the page after a wrong password, and lets the browser send it again, has tried once more. The other way would keep the email in a cookie.

**Running the service**
- A backup is one folder with everything. One organization can be put back while the others go on; what it replaces is kept.
- The log names ids, never an address or a word of a visitor. A visitor's network address stands only in the lines about abuse.
- 500 organizations are kept open at once. The others open when somebody needs them.

**What changes for an install** (for the release notes)
- `formward token create` needs a name.
- An action on a form that isn't there answers "not found".
- Wrong passwords are counted exactly, also when many come at once.
- A busy database says that it is busy.
- An export with more than 200 field names puts the rest into one last column, "Other fields".
- "Sign in" and "Sign out" are the words everywhere, and the descriptions of a few agent tools are more neutral.

**How I worked**
- The full gate found two more things of that kind at the very end (section 4).
- GitHub's run was red for small reasons several times: a package a little under its minimum of coverage, and tests that relied on a lucky
  moment. Each such test waits for a named moment now.
- One set of tests was first written by an agent that builds. They were gone over by a test author before the build began.

## 7. Questions for you

Each has my pick, and nothing waits for them.

1. **Pressing twice (AC9).** May the actions above go on answering as they do for an id that isn't there? Or should they say "not found", also to
   whoever only pressed twice? *Pick: as it is.*
2. **An address outside of the organization can't stop its emails by itself;** only the organization can. *Pick: a link "Stop these emails", in
   phase 4 with the one that ends a waitlist's emails.*
3. **Waitlists aren't limited in number;** their sign-ups count as messages. *Pick: as it is.*
4. **Pages nobody drew** (a member's view of some settings, the states listed in the epic under T16) were made from the shared parts. The pictures
   are in `planning/qa/phase-2/`. Is there one you want otherwise?

## 8. What only you can do before this works for real

- A domain and its certificate, and a mail server for the service's own emails.
- The text of the terms and the privacy policy (phase 6 brings the pages).
- Nothing of it is needed for phase 3.
