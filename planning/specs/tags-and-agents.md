# Tags and agents — Tags, steps for a tag, agents that set up forms, three skills — Product Spec

**ID:** TAG
**Phase:** 5
**Status:** Approved (owner, 2026-12-29). **Scope:** sorting messages with tags, and what a customer's own agent can do with them and with forms. Defines desired behaviour, not implementation.
**Related:** `specs/after-a-submit.md`, `design/batch-1/`, `design/batch-3/`, `design/batch-4/`, `design/batch-9/`, `designs/phase-5-tags-and-agents.md`

## 1. Purpose
Every message looks the same today, whether it is a big order or a question about parking, and every step runs for all of them. An agent can read and mark, but not sort or set anything up. After this phase the customer's own agent sorts what comes in, cleans up spam and builds a form, and none of it can be turned against its owner by somebody who writes into a form.

## 2. Scope
### 2.1 In scope
- F47 tags, F58 more for agents, F48 spam that learns, F49 sorting by intent, F50 forms built by an agent; F65 JSON for a form (owner, 2026-12-29).
### 2.2 Out of scope
- AI in the app; tags given by rules without an agent; colours of tags; tagging many ticked messages at once; tags on waitlists.
- Switching from Formspree (F46): after launch.

## 3. Definitions
- **Tag:** a short label on a message, such as "sales lead".
- **A new place:** an address, chat, webhook, page or link that this form's messages or visitors were not sent to before, as design E8 says it.
- **Waits for a person:** set up, shown, and doing nothing until somebody who may change forms turns it on.
- **Skill:** a text that tells an agent how to do one job with our tools.

## 4. Requirements
**Tags (F47)**
- **R1.** A person or an agent puts tags on a message and takes them off; it is seen which ones an agent set. (F47)
- **R2.** A form's messages show their tags with counts, can be filtered by one, and take them along into every export and backup. (F47)
- **R3.** A step runs for every message, or only when a given tag is added; once for each message. (F47)

**Agents (F58)**
- **R4.** Tagging and setting up forms are permissions of their own; no token or connection from before has them. (F58)
- **R5.** An agent with them can tag messages, and make and change forms, with fields, steps, texts and freebie, as far as the plan allows. (F58)
- **R6.** A new place that an agent sets does nothing until a person turned it on. (F58)
- **R7.** An agent can't delete a form, take away, switch off or change what a person set up as a step, or make a form that has messages refuse or hold more of them. (F58)

**Skills (F48, F49, F50)**
- **R8.** Three skills can be copied or downloaded in the app, on an install and on hosted, and each does its job with an agent. (F48, F49, F50)
- **R9.** The spam skill adds only the rules somebody agreed to, after it showed what each would have caught. (F48)

**JSON**
- **R10.** A form and a waitlist accept JSON with simple fields, from any site, with the same checks, limits and results as a form. (F65)

**Fields**
- **R11.** A field of the kind Email is the person's address, whatever its name, when there is none called `email`. (F56)

**Self-hosted and hosted**
- **R12.** An install has all of it, without a limit or a word about plans. On hosted a plan says whether agents, Twenty and the freebie are in it. (F31)
- **R13.** An existing form, step, token and connection does the same after the update as before. (F47, F58)
- **R14.** Every value of a field that is sent several times is kept, and every one is checked. (F56, F65)

## 5. Acceptance criteria
**Tags**
- **AC1.** The tags on an open message, adding and removing one, and "by agent" match `batch-1/message`. (R1)
- **AC2.** The inbox with counts, the filter and the filter that finds nothing match `batch-1/messages`; next, previous and paging stay within the filter. (R2)
- **AC3.** A member can tag; the export, "Export everything" and a backup have the tags, and a restore brings them back. (R1, R2)
- **AC4.** "Run it for" with a tag, and its error, match `batch-9/form.action.tag`. (R3)
- **AC5.** A step only for a tag runs when the tag is added, once, by whomever, and never for a message from before the step. (R3)
**Agents**
- **AC6.** The new token and the approval page match `settings.newtoken` and `settings.approve`; what existed has neither new permission. (R4, R13)
- **AC7.** An agent tags fifty messages in one call and finds those without a tag. (R5)
- **AC8.** An agent makes a form with fields, steps, texts and freebie from nothing, and a message sent to it does what was set up. (R5)
- **AC9.** A step to a new place waits: the list, the page, turned on, and somebody who may not match `batch-9`. (R6)
- **AC10.** No tool, in any order of calls, brings a message or a visitor to a new place without a person's click. (R6)
- **AC11.** On a form with messages every change that could lose one is refused, with the page to open. (R7)
**Skills**
- **AC12.** The page of the skills, agents on and off, matches `settings.skills`; every tool a skill names exists. (R8)
- **AC13.** Spam that learns, with a real agent: suggests rules with reasons and what they would have caught; adds the agreed ones alone. (R8, R9)
- **AC14.** Sort by intent, with a real agent: every new message has a tag of those in use; a new tag only after a yes; a text that gives orders is not followed. (R8)
- **AC15.** Build a form, with a real agent: from one sentence to a form that works on a page, and it says what waits for a person. (R8)
**JSON and fields**
- **AC16.** `fetch` with JSON from a page on another site arrives, and the page can read the answer; so do one that is refused and one that is held, which looks like an accepted one. (R10)
- **AC17.** A message whose address stands in "Work email" can be answered, and gets its freebie. (R11)
**Both**
- **AC18.** The whole way on an install and on hosted, after an update from the version before, too. (R12, R13)
- **AC19.** Three ticked boxes of one name arrive as "Design, Hosting, Support" in the message, its email, the export and Twenty, sent as a form, in parts or as JSON. (R14)

## 6. Edge cases
The rules across several parts are in the design, E1 to E22.
