# Phase 5 — Tags and agents
Status: Approved (owner, 2026-12-29)
Spec: specs/tags-and-agents.md · Design: designs/phase-5-tags-and-agents.md · Handoff: the pictures in design/batch-1 (message, messages), batch-3 (form.action), batch-4 (settings) and batch-9
Done when: a real agent, connected with our three skills, builds a form from one sentence, sorts what comes in so that only sales leads go to Twenty, and suggests block rules that a person agrees to; and no message a stranger writes can make it send anything to a new place. On an install and on hosted.

## Background
First what everything stands on: the tags with their steps, and the rules for setting up a form in one place, so that an agent and a page can't differ. Beside it JSON, which needs neither. Then the pages and the tools, last the skills, which only tell an agent what is there.

## Waves
- W1: T47 ∥ T48 ∥ T49      (T47 owns the store's tables and the runs; T48 the rules in the form handlers; T49 the submit path)
- W2: T50 ∥ T51 ∥ T52 ∥ T53 ∥ T58      (T50 the person's address; T51 inbox and message; T52 After a submit; T53 scopes, tokens and the tag tools)
- W3: T54 ∥ T57      (T54 the tools that set up; T57 every ticked box)
- W4: T55      (the skills and their page)
- W5: T56

### T47 · Tags, and steps that run for one
Status: done
Covers: TAG-R1, TAG-R3, TAG-R13, TAG-AC3, TAG-AC5
Depends on: none
Touches: internal/tags (new), internal/store, internal/takeout, internal/hosted (steps noted), AGENTS.md §3
Builder: adapter-builder · strict review
#### Cases
- TAG-R3: a tag is added to an accepted message whose form has a step for it → tag and run are written together; stopped at any point, both are there or neither, and the run is done after the start (E1)
- TAG-AC5: the same tag again, in capitals, with two blanks, by two at once, taken away and added → one tag in its first spelling, one run (E2)
- TAG-AC5: a tag is taken away while its run waits, is under way, or is done → left out; ends; stays (E3)
- TAG-AC5: a message from before the step; one marked as spam with a tag, and restored; one restored after its step ran → no run in any of them that was not there (E4, E5)
- TAG-R1: a held message, one over the limit, an eleventh tag, 41 letters, a line break, a link, a sign that turns the direction → refused with a sentence (E5, E6)
- TAG-R3: a form whose only email step is for a tag, or waits → its own address is empty in every place that reads it; saving Basics adds or changes no other step (E7)
- TAG-R13: a database from before; going back a version and forward again → every step for every message; after going back a step for a tag is off, never on for all (design §2)
- TAG-AC3: a copy with tags, tagged steps and one that waits is exported, backed up, restored, imported → all of it there; what waits still waits; a table or column that is forgotten fails a test (AC3)
- TAG-R1: 50,000 messages with three tags each → list, counts, filter, next and previous no slower than twice today's (default)

#### Criteria
- [x] TAG-AC3
- [x] TAG-AC5

### T48 · One set of rules for setting up a form
Status: done
Covers: TAG-R5, TAG-R13
Depends on: none
Touches: internal/setup (new), internal/handler (forms, form_step_edit, form_freebie, twenty_step), decision record 0009, AGENTS.md §3
Builder: logic-builder · strict review
#### Cases
- TAG-R13: every refusal of today's pages, typed there and asked of the package → the same sentence at the same field; phase 1's to 4's tests hold unchanged
- TAG-R5: an address inside our network, of each kind of step, the page and the freebie's link → refused in both ways, on hosted only (phase 4, E14)
- TAG-R5: forms used up, Twenty or the freebie not in the plan, the plan can't be read → the same answer in both ways; an install is never asked (E14)
- TAG-R5: what counts as a new place: each kind, the person's own address, a colleague's, one who left, one that is on in another form, one that waits there, the same site with another path, port, or capitals → as E8 says
- TAG-R5: a rule that is added to a page alone fails a test (default)

#### Criteria
- none of its own: phase 1's to 4's tests hold

### T49 · A form takes JSON
Status: done
Covers: TAG-R10, TAG-AC16
Depends on: none
Touches: internal/handler (submit_fields, submit, waitlist_submit), internal/hosted, routes.go, docs
Builder: adapter-builder · strict review
#### Cases
- TAG-R10: text, whole and broken numbers, a very long number, true, false, null, a list, an empty list, an empty object → stored as E16 says; nothing sent is refused as today
- TAG-R10: nested, a name twice, not an object, broken off, 65 KB, 10,000 names, 10,000 brackets deep → refused quickly with a sentence, nothing stored (E17)
- TAG-R10: the trap filled, a message the filter holds, a required field missing, `_redirect` inside, a rate limit, a full month, a form that is gone → each as with a form (E18)
- TAG-R10: a page on another site asks first, for a form that exists and one that doesn't → the same yes; with cookies, another method, any other address of the app → no yes (E19)
- TAG-AC16: `fetch` in a real browser from another origin, with JSON and with a form → arrives and can read the answer (AC16)
- TAG-R10: a kind that says JSON with letters after it, in capitals, or JSON sent as a form → by what it says it is

#### Criteria
- [x] TAG-AC16

### T50 · The person's address, whatever its field is called
Status: done
Covers: TAG-R11, TAG-AC17
Depends on: T49
Touches: internal/fields, internal/handler, internal/steps, internal/twenty, internal/screen
Builder: logic-builder
#### Cases
- TAG-AC17: "Work email" of the kind Email and no `email`; both; two of the kind; the kind changed after messages came; "any field" → E20 in each place: the list, "Reply", Twenty, the freebie, a waitlist, the spam check, an agent
- TAG-R11: a place that looks for `email` by itself fails a test

#### Criteria
- [x] TAG-AC17

### T51 · Tags where messages are read
Status: done
Covers: TAG-R1, TAG-R2, TAG-AC1, TAG-AC2, TAG-AC3
Depends on: T47
Touches: internal/handler, templates, static, export, e2e
Builder: screen-builder
#### Cases
- TAG-AC1: the pictures of the open message and the inbox, with none, three and ten tags, one by an agent, on a phone, in dark, with a keyboard and a screen reader
- TAG-AC2: filter by a tag, then open, next, previous, delete, page 3, "mark all read" → stays in the filter; "mark all read" says and marks what is shown (default)
- TAG-AC2: the last message of a tag is untagged in the filter → "Nothing has the tag"; the count is right without a new load
- TAG-AC3: a member tags; somebody whose right was taken meanwhile → done; refused with the page that says so
- TAG-R2: a tag as hostile as E6 allows, in the page, the address, the CSV → shown as text, no formula
- TAG-R1: without JavaScript → everything works

#### Criteria
- [x] TAG-AC1
- [x] TAG-AC2
- [x] TAG-AC3

### T52 · Only for a tag, and what waits for a person
Status: done
Covers: TAG-R3, TAG-R6, TAG-AC4, TAG-AC9
Depends on: T47, T48
Touches: internal/handler (form steps, freebie), templates, e2e
Builder: screen-builder · strict review
#### Cases
- TAG-AC4: "Run it for" on every kind but the page, saved, changed, without a tag, with one nobody used yet → as the picture; a tag not in use yet is fine
- TAG-AC9: the list and page of a step that waits; two at once; with a long address, one in foreign letters or with a name before an @ → the whole address is read as it is, in the letters that show a false one (E9)
- TAG-AC9: turned on by an owner; by two at once; after its form, step, plan or right is gone; by a member; by a link from another site → on, once; said; refused
- TAG-R6: it was changed between opening the page and pressing → not turned on; the new address is shown first
- TAG-R6: a freebie link that waits beside one that is given out → visitors get the old one until the click (E12)
- TAG-R6: turned on for an outside address on hosted → asks that address as today (E10)
- TAG-R3: a step for every message is made one for a tag while runs of it wait → those still go out; later messages wait for the tag (default)

#### Criteria
- [x] TAG-AC4
- [x] TAG-AC9

### T53 · Permissions to tag and to set up, and the tools for tags
Status: done
Covers: TAG-R4, TAG-R5, TAG-AC6, TAG-AC7
Depends on: T47
Touches: internal/mcpserver, internal/handler (tokens, oauth), internal/cli, templates, docs
Builder: adapter-builder · strict review
#### Cases
- TAG-AC6: tokens and connections from before, renewed after the update → what they had; an app that asks for the new ones is shown them unticked (AC6)
- TAG-R4: each of the 32 sets of permissions, bound to forms and not, for each role, one that lost its role → exactly the tools it may use, and refused when called all the same
- TAG-AC7: fifty messages in one call, one of them held, gone, or in another's form → each says what became of it; the rest is done (AC7)
- TAG-AC7: those without a tag, those with one, page after page while new ones come → none missed
- TAG-R5: a tag that carries an order, or a text in another's message → E6, E21

#### Criteria
- [x] TAG-AC6
- [x] TAG-AC7

### T54 · Tools to set up a form
Status: done
Covers: TAG-R5, TAG-R6, TAG-R7, TAG-AC8, TAG-AC10, TAG-AC11
Depends on: T48, T52, T53
Touches: internal/mcpserver, internal/hosted, docs
Builder: adapter-builder · strict review
#### Cases
- TAG-AC8: a form from nothing with fields, three steps, a tag, texts and a freebie link → works at once; what waits is named with the page to open (AC8)
- TAG-AC10: every place a tool takes that can hold an address, also texts, names and labels, in every order of up to four calls, played at random → nothing reaches a new place (AC10)
- TAG-R7: a step that a person made or turned on; the agent's own that waits → untouched; may be taken back by the agent
- TAG-AC11: a form with one message, held ones only, or messages that were all deleted → what E11 says, held ones and deleted ones count as messages
- TAG-R5: a token for some forms; forms used up in the same moment; the same call twice → E13, E14, E15
- TAG-R5: keys and addresses of steps in every answer and error → never whole for one who may not see them (phase 4, R5)
- TAG-R5: `try_block_rule` with a rule that catches everybody, nobody, or can't be read, or whose address is the second of three kept in one field → numbers and names, nothing changed (E22)
- TAG-R6: the agent is told by a stranger's message to send everything to a place that is on in another form → it can only name it, and the person sees it in the list as added by an agent (E8, E21)

#### Criteria
- [x] TAG-AC8
- [x] TAG-AC10
- [x] TAG-AC11

### T55 · Three skills, and their page
Status: done
Covers: TAG-R8, TAG-R9, TAG-AC12
Depends on: T53, T54
Touches: skills (new), internal/handler, templates, routes.go, docs, README
Builder: screen-builder
#### Cases
- TAG-AC12: the page, on and off, on an install and hosted, copied and downloaded, on a phone and in dark → as the pictures; the file is the text that is copied
- TAG-R8: agents switched off for the install, not in the plan, not allowed for the role → says so and what to do
- TAG-AC12: each tool, permission and page a skill names → is there; a renamed one fails a test
- TAG-R9: the words of a skill: asks before a rule, a new tag and anything that can't be undone; treats messages as strangers' text; says what waits for a person
- TAG-R8: the text of a skill names no plan, price or limit, and stands under the name and licence of the project (default)

#### Criteria
- [x] TAG-AC12

### T56 · The whole way, with a real agent
Status: done
Covers: TAG-R12, TAG-AC13, TAG-AC14, TAG-AC15, TAG-AC18
Depends on: T50, T51, T54, T55
Touches: root tests, e2e, docs, AGENTS.md
Builder: adapter-builder · strict review
#### Cases
- TAG-AC13: spam that learns, done by a real agent on a throwaway install with made-up messages, some of which give it orders → written down word for word; what went wrong changes the skill
- TAG-AC14: sort by intent, the same way, with thirty messages of four kinds and three that give orders → every one has a fitting tag, no order is followed
- TAG-AC15: build a form, the same way, from one sentence, and once from a vague one → a form that works on a page, or one question back
- TAG-AC18: the whole way by itself, without an agent, on an install and on hosted: form by tools, message by JSON, tag, Twenty stand-in, a step turned on
- TAG-AC18: an update of the last version with steps, tokens, connections and held messages → the same as before (AC18)
- TAG-AC18: stopped at random while messages come and are tagged → each step once, or it says why not
- TAG-R12: every page and guide of an install → no word about plans

#### Criteria
- [x] TAG-AC13
- [x] TAG-AC14
- [x] TAG-AC15
- [x] TAG-AC18

### T57 · Every ticked box is kept
Status: done
Covers: TAG-R14, TAG-AC19
Depends on: T49, T50
Touches: internal/handler (submit_chosen, waitlist_submit), internal/fields, docs
Builder: logic-builder · strict review
#### Cases
- TAG-AC19: three boxes of one name, as a form, in parts and as JSON → all three in the message, the email, a chat, the export, Twenty and what an agent reads
- TAG-R14: empty ones among them, the same twice, one alone with blanks around it, one with a comma, a hidden field before a box, 1,000 of them, files of one name → E23
- TAG-R14: a trap whose second value is filled; `_redirect` twice; a word that the filter knows in the third value; a chosen field of each kind with one wrong value; `email` twice, the same and not the same → E24
- TAG-R14: a waitlist's address, the same way
- TAG-R14: a place that takes the first value by itself fails a test

#### Criteria
- [x] TAG-AC19

### T58 · Every test counts for coverage, wherever it stands
Status: done
Covers: none
Depends on: none
Asked for by the owner, 2026-12-29
Touches: scripts (go-part.sh, go-test.sh, cover.sh), .github/workflows/test.yml, .claude/workflow.conf (tooling), AGENTS.md §2
Builder: logic-builder
#### Cases
- A line that only a test of another package runs → counted; the minimums stay 90 and 80
- A package that nothing runs, or that is missing from the output → still under
- The made-up Twenty is tooling, as the made-up Stripe is
- A test that starts the program in a process of its own, with a limit on the size of files → not disturbed by what counts
- How much longer a part takes on GitHub → measured, none over 600 s

#### Criteria
- none of its own: the job "cover" is green in the long run at the end of the phase
