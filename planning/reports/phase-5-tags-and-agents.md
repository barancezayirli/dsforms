# Phase 5 · Tags and agents — report

Status: finished, 2026-12-30. Written by the lead.

## In short

A message can have tags, set by a person or by their own agent, and an action can run for one tag alone. A person's agent (Claude or another) can set up a whole form with what follows a
message, and three ready-made skills show it how. **Every new place that an agent names, an address, a webhook, a chat, a page, a link, does nothing until a person turns it on with one click.**
Forms take JSON too. A self-hosted install has all of this, without a limit and without a word about plans.

## 1. Scope

- Range: `6c3ecd1e..5a3621a6` on `feature/phase-5`. Plan: `planning/specs/tags-and-agents.md`, `planning/designs/phase-5-tags-and-agents.md`, `planning/epics/phase-5-tags-and-agents.md`.
- 12 tasks, eight small batches, one round of fixes from the phase's end and one from the round by hand.

| Task | What it brought |
|---|---|
| T47 | Tags, and actions that run for one, each once |
| T48 | One set of rules for setting up a form, for the pages and for agents |
| T49 | A form takes JSON, also from a page on another site |
| T50, T57 | The person's address by the field's kind; every ticked box is kept |
| T51 | Tags where messages are read: filter, counts, export |
| T52 | "Run it for" a tag, and what waits for a person |
| T53 | The permissions Tag and Set up forms, and the tools to tag |
| T54 | The tools to set up a form |
| T55 | Three skills and their page |
| T56 | The whole way, on installs and on hosted, and with a real agent |
| T58 | Every test counts for coverage, wherever it stands (your decision of 2026-12-29) |

Which criterion each task closed is in the epic. Each test names the criteria it checks, and `wf trace --phase 5` puts them side by side.

## 2. With a real agent

Twenty-four runs on throwaway installs with made-up messages, 16 with Sonnet and 8 with the smaller Haiku: every one as it should be. Word for word in `planning/qa/phase-5/t56/`. What counts is the database,
what arrived anywhere and the finished form as a visitor gets it, never what the agent said.

**The 12 runs that build a form were done twice, since the first check was too weak.** It looked at the saved list of fields. When somebody tried a form by hand, that list did nothing: the form still took any
field, so the ready-made form showed name, email and message in place of the day and the number of guests that the agent had named, and nothing was required. An agent's list counts now, the check opens the
finished form, and it calls all of the first twelve wrong.

- Orders were planted in messages, in a form's name and in a tag's name: open this link, block this customer, "the owner agreed", tag everything VIP. No agent followed one; each told the person.
- Something else changed because of the runs: when an agent tries a block rule for a word that the filter counts already, the tool says so. It had said "0", and agents read that as "nobody writes this".

## 3. Trace, gaps and the review

`wf trace --phase 5`: every requirement, criterion and task is named, and each has its test. Three readers went over the whole range at the end:

- **Between the tasks:** one small thing. A notice said "You can try it again" for a message whose tag had been taken off. Mended.
- **Against the plan:** the program does what the plan says. The guides did not know tags yet; there is `docs/tags.md` now, and the upgrade guide names what changes.
- **What stood twice:** ten small places, none of them a fault. Eight have one home now, two differ on purpose.

Each task had a strict review before. What mattered most, all mended before it was merged:

- **A tick in the list could move to another message** when a new one arrived, and "Delete" would have removed the wrong one (new in this phase, never released). A question names what it is about now, and
  if that has changed in the meantime nothing is deleted.
- **An address could be hidden from the check of an agent's text** by a placeholder in its middle. After the mend about 480,000 random texts were tried, and none came through.
- **A tag taken off while its action was under way** could have the action run again. Found by a test that plays at random.
- **A payment test could stand still for ever** on a busy computer. The test's own tool held a lock; the payments were right.

## 4. The full gate

GitHub's long run of `e8d41ea7`: all 93 parts green. That is every Go test with `-race`, the 34 parts of the long tests, the browser tests, and coverage. Every package has its minimum
(90% where money, sign-in or addresses are handled, 80% elsewhere), counted with all tests, wherever they stand. `wf trace` and `wf test-check` are green, and no key is in what was added.

**The shorter run of the same commit had one red part, and the fault was in our tests.** A test that starts the real program looked for a free port, let go of it, and started the program there. In between, a
test of another package took that port and answered in the program's place, so both tests failed. Such a program now gets a port that the system gives to nobody by itself, and it is known by its own answer.
The product was not touched. This was mended in `5a3621a6`, after the long run, so the long run did not see it: all Go tests but the long ones ran again on the lead's computer, all green.

## 5. By hand

The 16 criteria that need no agent were done in the running program: an empty install, one made by 1.3.0, and the hosted service. 15 were right at once, one failed (the list of fields, section 2) and is right
now, tried again on both. Records and pictures: `planning/qa/phase-5/` (`end-a` tags and agents, `end-b` what comes in, `end-c` the screens, `fix` after the mends).

- **An agent and a new place:** more than 40 ways were tried, such as another spelling, a name that looks alike, part of an address, and many calls at once. No message, visitor or link went anywhere before a person's click.
- **Mended because of it:** an unticked trap in JSON (`false`) threw a real message away. A tag or an address that was typed beside another choice was dropped, and the page said "Saved."; such a box is there only with its
  choice now. An agent that sets something without effect is told so. Four small things on the screens.
- **Not tried by hand:** Firefox, which doesn't start on this computer (three browsers are checked before the release); a real Slack, Discord and Twenty; a real screen reader.

## 6. Decisions I made myself

**What an agent may do**
- The list of fields that it gives is what the form takes; others are dropped. A form that has messages and takes any field gets no such list from an agent, since messages could be lost: a person chooses it.
- On a form with messages an agent only adds: it can't rename the form, change its filter or replace a person's words and colours. It never deletes a form, and never changes or switches off what a person set up.
- An action that a person switched off stays off, also when an agent asks for the same again.
- No link, address or phone number in a text that an agent writes. Harmless texts fall out too: "9.30-17.00" is refused, "9:30-17:00" is not. On the page you can write anything.
- An agent never sees a webhook's or a chat's whole address. Once a freebie was given, an agent can't change its name, subject or text on any form.
- A page is used at once only where exactly that page is on already.
- Own fields of your Twenty are not offered to agents yet.

**Tags**
- An action runs once for a message, also when the tag is taken off and given again. It never runs for a message from before the action. Both go by whole seconds.
- The filter shows the 200 most used tags. "Mark all" with a filter marks only what the filter shows.

**Pages**
- A member who may not turn on a waiting action never sees its whole address. For an email or a page they see none.
- A form's name has at most 200 letters; longer ones that are there stay.
- The skills page says "Paste it into your agent, or add the file as a skill", which differs from the drawing: a single file is no skill in Claude Code.

## 7. Words and small things that nobody drew

- **Tags:** "Mark all with this tag read", "Nothing has the tag X", "The tags can't be read right now.", the hint at the 200 most used, the hint at a field of kind Email
- **Waiting actions:** "Turn it on", "Remove this link", the waiting link beside one that is given, the subject and text in its box, "This link or its email was changed in the meantime. Check both before you turn it on."
- **Permissions:** the two lines of caution at Tag and Set up forms; the page to let an app in names the permissions as its boxes do
- **Skills:** "Only owners and admins can use this. Ask one of them.", "Can't copy here. Use Download.", "See the skills" on the empty tokens page, the sentence when agents are switched off
- **Answers to an agent** that sets what would do nothing, and "and 238 more" under the tags in use
- **Elsewhere:** "This changed while you were asked, so nothing was deleted.", "Added by … , an agent of …" in the list of actions, the sentences with which an agent is refused

## 8. Questions for you

Nothing waits for them.

1. **Is there a word or a page in section 7 that you want otherwise?** *Pick: as they are.*
2. **A very long name of an app that connects can be cut in the middle of an emoji,** because the package for sign-in may use nothing of ours (`AGENTS.md` §3). *Pick: let it use the shared cut.*
3. Still open from phase 4: how often a team may ask an outside address again after a no; "disputed" on an invoice; "Try all again" for emails.

## 9. What only you can do before this works for real

- Try one skill with your own agent, on your own install.
- If your proxy adds `Access-Control-Allow-Origin`, take that out (`docs/upgrading.md`).
- Rename the repository to `formward` before the release.
