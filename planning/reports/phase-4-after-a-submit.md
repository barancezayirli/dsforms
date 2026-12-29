# Phase 4 · After a submit — report

Status: being finished. Written by the lead.

## In short

The owner of a form chooses what happens after somebody sends it: an email, Twenty, Slack, Discord, a waitlist, a webhook, a page of their own, in the
order they like. Each message says what happened next and why something didn't, and what failed is tried again by itself. A form can have chosen fields,
a ready-made form for any site, and a freebie that a visitor gets on the page and by email. Whoever gets emails can end them with one click. A
self-hosted install has all of this, without a limit and without a word about plans.

## 1. Scope

- Range: `a557aeb3..HEAD_SHA` on `feature/phase-4`. Plan: `planning/specs/after-a-submit.md`, `planning/designs/phase-4-after-a-submit.md`,
  `planning/epics/phase-4-after-a-submit.md`. How the real Twenty behaves, tried on two versions: `planning/research/phase-4-twenty.md`.
- 15 tasks, and the rounds of fixes from the phase's end.

| Task | What it brought |
|---|---|
| T32 | Every step is written down with its message, done once and tried again when it fails |
| T33 | Every call to Twenty that is needed, tried against a real one of today and an old one |
| T34, T35 | Choosing the steps; what happened next, on each message, with "Try again" |
| T36 | The person is saved in Twenty, with their company and a note |
| T37 | The person is put on a waitlist |
| T38 | The fields a form accepts, and the form's settings in sections |
| T39 | A ready-made form for any site, with one line to paste |
| T40 | Leaving a waitlist with one click, also from the mail program |
| T41, T42 | A freebie, on the page and by email, and who got it |
| T43 | A plan says whether Twenty, the freebie and one's own name are in it (hosted) |
| T44 | "Made with Formward" can be switched off |
| T45 | An address outside the organization ends a form's emails by itself (hosted) |
| T46 | The whole of it, on both kinds of service |

Which criterion each task closed is in the epic, with its tests in `planning/progress/phase-4/`.

## 2. Trace and gaps

`wf trace --phase 4`: every requirement, criterion and task is named, and none is without a test. Then somebody read the tests of all 52 criteria one by one: 47
were proven, five only in part. Those five have their missing tests now. Four readers went over the whole range: sending, what visitors see, what departs from the
plan, and what exists twice.

- **What existed twice has one place:** Twenty's errors in words, what a clock set back does to a claim, the pages a visitor sees, what a chat gets.
- **The design was changed where the truth was another:** E15 to E23 and E63 after trying the real Twenty, E17 for a Twenty that asks to wait for a whole day, and who waits
  for room on a waitlist (section 6).
- **Three guides are new:** what happens after a submit, freebies, Twenty (`docs/`).

## 3. The review

Each task had a strict review, Twenty, leaving a waitlist and the freebie's email several. Every finding was mended, its test first. The ones that mattered most:

- **A rest for a mail server that fails could be made longer without end** where two organizations were waiting for it. Found by a scene, after I had read the rule and thought
  it right.
- **A step's own time could end while its email was on its way.** It is said now that it may have arrived, and it isn't sent a second time without asking.
- **A restore that was refused could leave the browser without the reason,** since the answer came before the file was sent.
- **"Is there room for a copy?" asked the wrong question** where two folders are one disk under two names, as in Docker.
- **A bigger plan that was paid in the very moment in which something else was noted could be lost** (phase 3; found because a test of it failed about once in 25 runs, and the
  test was right). The order is turned round: what waits for the bank is closed first. The new test pays at each of
  99 moments in turn. Three more mends around it: on the last day before Stripe closes a payment by itself a choice is noted even if our own closing fails; after a note that
  was refused somebody looks again; and a closing that Stripe refused is no longer taken for a note that failed.
- **Eight tests at the end depended on how fast the computer is.** None hid a fault of the program. They wait for what they mean now, and somebody else judged that each
  proves as much as before; one finds a lost step now that it had missed.
- **The night round hardly moved on a slow disk while many visitors wrote.** Every message made two small writes of its own to the main database, and the night stood behind them
  in the queue. What waits is written together now: more than ten times as many organizations in the same minute, and the long night test takes 2 minutes in place of more than 15
  (measured in Linux with four processors; one measurement each).

## 4. The full gate

GATE_LINES

## 5. By hand

Each of the 52 criteria was done in the running program, or held against its drawing. Records and pictures: `planning/qa/phase-4/` (a: the steps, b: visitors and waitlists,
c: the screens).

- 47 as they should be at once: the program killed in the middle of 30 messages; 40 messages to Twenty at once; Twenty's answer lost four times in a row, and still one contact;
  an install made by 1.3.0 updated.
- Five looked different from their drawing in something. Mended: a text box that showed two lines of a letter; a preview that cut off the end of a form; the place of a button.
  Two more signs in the list of steps, and a hint about the name of an email field. No check had seen the first two: none looked at whether a box hides
  part of what is in it. That is asked of every page now.
- **Different on purpose:** "Email sent" without "to you", since the address is often a colleague's; a field's hint stays above its error; the form's name in the bar over each
  of its pages; the sentence that a trap must not have the name of a field.
- **Not tried by hand:** a redirect from a public server to an address inside our network (it has tests); a real screen reader; a real mail program's button; a real Slack and Discord.

## 6. Decisions I made myself

**Steps**
- A step is tried five times, over about seven hours, then it says "failed" and waits for "Try again". "Try again" asks for the right to mark a message.
- After a stop, a message's email goes again where it isn't known whether it arrived. A waitlist's email doesn't.
- After a backup is restored nothing is sent by itself.

**Twenty**
- Only empty fields are filled: what a colleague wrote stays. At most 60 calls a minute. Where Twenty asks for a pause a whole day long, the step fails.
- "Export everything" says that a key is set, never the key. A backup holds it, since a restored install has to go on.

**Waitlists**
- Whoever waits for room on a list and then sends a form that adds to it is put on it at once, with number and confirmation. The approved plan said "goes on waiting".
- A clear no of a mail server is taken at once; anything else gets three tries in 11 minutes.
- An owner's removal stands: signing up by a form's step doesn't bring the person back. Who left can come back only by themselves, in the old place.

**Freebies**
- Files are in the database, up to 10 MB: backup, restore and export know them by that. 200 MB of them copy in about a second and a half.
- With the message goes its download link, and the question before says so.
- An install sends at most three emails a day to an address that a visitor typed in. A name with a link in it is left out.
- A freebie can be prepared while the plan lacks it. An upload may take ten minutes.

**The Formward name**
- Off on an install unless switched on; on for the hosted service unless switched off.

## 7. Questions for you

Each has my pick, and nothing waits for them.

1. **Pages nobody drew.** You had their pictures; the newest are `planning/qa/phase-4/c/undrawn-*`. Is there one you want otherwise? *Pick: as they are.*
2. **After a no, a team can ask an outside address again** three times a day, without an end. *Pick: once a day, and after three noes not at all.*
3. **An invoice whose payment is disputed says "paid".** *Pick: "disputed".*
4. **"Try all again" for emails,** as Twenty has it. *Pick: later, when somebody misses it.*

Answered on 2026-12-29: `internal/handler/ready.go` always gets a strict review now; a nightly comparison of what was paid with what each organization has comes in phase 6. With the plan of phase 5: a form
accepts JSON too (T49), and a field of kind Email is the person's address, whatever its name (T50).

## 8. What only you can do before this works for real

- "Send a test" once with a real Slack, a real Discord and your own Twenty.
- Behind nginx: no limit on the size of a restore (`docs/operations.md`).
- Rename the repository to `formward` before the release: the "Made with Formward" link leads there.
