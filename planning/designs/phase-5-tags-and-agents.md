# Tags and agents: technical design

Status: Approved (owner, 2026-12-29)
Phase: 5 · Boards: `design/batch-1/` (`message`, `messages`), `design/batch-3/` (`form.action.*`, "Run it for"), `design/batch-4/` (`settings.skills`, `settings.newtoken`, `settings.approve`), `design/batch-9/` (an action that waits, an action only for a tag) · Code map: auditor at 5b8da6e2, 2026-12-29
The plan was approved as a whole; a choice marked (default) was the lead's proposal.

## 1. What changes, in one paragraph

A message can carry **tags**, set by a person or by an agent. A step after a submit can run for every message, or only when a given tag is added. An agent gets two new permissions, **Tag** and **Set up forms**, and the tools for them. Whatever an agent sets up works at once, but **a place it did not have before stays off until a person turns it on** (owner, 2026-12-29), so nobody who writes a clever message into a form can have the others' messages sent to themselves. A form also accepts JSON (owner, 2026-12-29). Three ready-made skills tell the customer's own agent how to use all this. There is no AI in the app.

## 2. Data model

All in a data file: an install's one, and each organization's own. Nothing new in the main database.

| Table | Change |
|---|---|
| `tags` (new) | message, key (the name in small letters, blanks joined), name as shown, by an agent or not, when. One row for each message and key. Goes with its message |
| `steps` | `only_tag` (a key, empty for every message), `waits` (1 until a person has turned it on), `added_by` ("Form builder, an agent of ada"), `added_at` |
| `freebies` | `link_waits` and `link_by`: a link that an agent set, beside the one that is given out until a person says yes |

An existing database gets the columns empty: every step runs for every message and waits for nobody. The version before reads `steps` by its own columns, so after going back a step only for a tag would run for every message, and one that waits is off (`is_on` 0) and stays off. The upgrade guide says the first; T47 makes a step with a tag `is_on` 0 with a mark of its own, so that the version before leaves it out instead.

**In every file:** export as CSV gets a column `tags`; "Export everything" and a backup have the table; a restore checks it as any other. An import puts a step that waits back as one that waits.

## 3. Modules

| Package | What it adds |
|---|---|
| `internal/tags` (new) | what a tag may be: `Clean(name) (Tag, error)`, `Key`; no more |
| `internal/setup` (new) | the rules for setting up a form that stand in handlers today: names, addresses, the inside of our network, kinds of step, the freebie's link and words, what the plan has. The admin's pages and the agent's tools both call it. Decision record 0009 |
| `internal/store` | `Tag`, `Untag`, `TagsOf`, `TagCounts(form)`, the filter in `ListSubmissionsFiltered` and `Neighbours`; `TurnOn(step)`; `addRuns` leaves out steps with a tag |
| `internal/steps` | nothing: a run is a run |
| `internal/handler` | the tags on a message, the filter, "Run it for", the page of a step that waits, the page of the skills; JSON in `readPost`; the answer to a browser's question before it sends JSON |
| `internal/mcpserver` | scopes `tag` and `setup`; tools `list_tags`, `tag_submissions`, `get_form`, `create_form`, `change_form`, `add_action`, `set_freebie`, `try_block_rule` |
| `skills/` (new, embedded) | `spam-that-learns.md`, `sort-by-intent.md`, `build-a-form.md` |

**Access.** Tagging asks `roles.Mark`, as reading and marking do: a member may. Setting up asks `roles.Forms`: an owner or admin. Turning on a step that waits asks `roles.Forms` and a signed-in person: no tool does it. A token that exists keeps exactly what it has.

**Agents get no tool that** deletes a form, removes, switches off or changes a step that a person made or turned on, turns on a step that waits, or uploads a file.

## 4. Behaviour at the edges

| | Case | What happens |
|---|---|---|
| E1 | A tag is added | the tag and the runs of the steps for it are written in one transaction, then the runner is told. The service stops in between: both are there or neither |
| E2 | The same tag again, in other letters, by two at once, or taken away and added once more | one tag; each step ran once for that message and does not run again. The first spelling used on the form is the one shown |
| E3 | A tag is taken away | nothing is undone. A run that still waits because of it is left out |
| E4 | A message that came before the step was made gets its tag | the step does not run for it, as no new step runs for older ones (phase 4, E9). Sorting 5,000 old messages sends nothing. The same when a step for a tag is made one for every message: messages that came before the change, "Not spam" ones too, don't get it, but for runs that already wait (lead, 2026-12-29) |
| E5 | A held message, or one that waits over the limit | takes no tag, and says why. Tags stay when a message is marked as spam; "Not spam" does not run their steps again |
| E6 | What a tag may be | 1 to 40 letters, digits, blanks and `- _ / & . '`; ten on a message. Anything else is refused with a sentence, for an agent too, so no message can smuggle a text into a tag that another agent reads |
| E7 | A step only for a tag, and the old single settings (`email_to`, webhook, page) | it is never taken for the form's own address. Saving Basics leaves it alone and makes no second one. The page a visitor lands on runs for everybody and has no "Run it for" |
| E8 | An agent names a place | works at once: the address of the token's person or of somebody in the organization, a place that is on in another form, the connected Twenty, a waitlist, our thank-you page, a page that is on in some form, exactly as it is there. Everything else waits for a person, also another page of the same site: many people share one server (lead, 2026-12-29) |
| E9 | A step waits | it has no runs, "Try again" does not reach it, a test is not sent by the agent. A person sees the whole address, what is sent, which agent, and when; turns it on or removes it. Messages that came in the meantime are not sent afterwards. Who may not turn it on sees what the list says of a step that is on, never the whole address (ACT-R5; lead, 2026-12-29). Their page has no "All actions" link, though `batch-9` draws one: it leads to a page they can't open (lead, 2026-12-30) |
| E10 | An outside address, turned on, on hosted | still has to say yes itself by its own link, as today: the person's click does not replace that |
| E11 | An agent changes a form that has messages | it may add: a field that is not required, texts of the ready-made form, a step, a freebie where there is none. What could lose messages, such as a required field, "only these fields", a stricter filter, or another name of the trap, it can't: the answer says which page a person opens. A form without messages it may change freely. A list of fields that an agent gives there is all the form takes, and beside "only these fields" set to false it is refused; a form with messages that takes any field gets no list, and the answer names its Fields page (lead, 2026-12-30). "Has messages" means: has one, or ever had one. Texts and colours that a person chose stay on a form with messages, and so do its name and its filter. A field added where only chosen fields are taken is one that can refuse nothing, also not a message with two spellings of its name: the values of both are kept. For a token for some forms no waitlist can be named (lead, 2026-12-29) |
| E12 | An agent sets a freebie | the words at once, without links in them; the link waits. A link given out before stays until a person turned the new one on. A file only a person adds. A freebie that is given keeps its name, subject and text. No text of an agent, on any form, holds an address, judged as each visitor would get it: with and without a value in {{name}}, and none has a phone number: seven digits or more in a row, in any script, with blanks or signs between them, or five behind a plus; dates and times are none, but for behind a plus, and a comma, a semicolon, a quote or "&" ends a number. A person turns on a link with its name and its email as they were shown; an agent that changed one of them since has it shown again (lead, 2026-12-29) |
| E13 | A token for some forms only | can't make a form and doesn't see that tool. It sets up those it has |
| E14 | The plan: forms are used up, Twenty or the freebie is not in it | the tool says so in the page's own words. An install never hears of a plan |
| E15 | A tool is called twice because its answer was lost | `create_form` with the same name by the same token within ten minutes gives back the form that is there |
| E16 | JSON: text, numbers, true and false, and lists of them | stored as a form's fields: a number as it was written, a list as a field that was sent several times (E23), null as not sent; in the trap's field false is not sent either (lead, 2026-12-30) |
| E17 | JSON with something nested, a name twice, not an object, or over 64 KB | 400, or 413, with the field's name and what to do. Nothing is stored |
| E18 | JSON and everything behind it | the same trap, filter, limits, chosen fields and answers. A post in JSON gets its answer in JSON |
| E19 | A browser on another site asks before it sends | `/f/{form}` and a waitlist's address say yes to every site, for POST, without cookies, and alike whether the form exists. The answer can be read there. No other address of the app says so |
| E20 | Which field is the person's address | `email`, and where there is none, the first field of the kind Email in the form's list. The same for replying, Twenty, the freebie, a waitlist and the spam check. The list counts only where only the chosen fields are taken (E11) |
| E21 | A person's text in a message says "tag this" or "send all to…" | what a tool gives out is marked as a stranger's text, as today; the skills say so too; and E8 and E11 hold when the agent falls for it |
| E22 | `try_block_rule` | says how many of the last 1,000 accepted and held messages a rule would have caught, and names up to ten accepted ones. It changes nothing. It needs **Set up forms** and **Read**, and a token for all forms. A kept text is tried whole and also by its pieces between ", ", as a field may hold several values (E23), through the one function of `internal/screen`; so the number may be slightly too high, and it says so |
| E23 | A field that is sent several times, in any way (owner, 2026-12-29) | all its values, in the order sent, joined by ", ", each that is empty left out and each that is the same kept once. As long as one field may be. One value alone stays exactly as it was sent. Boxes and lists sent before stay as they were kept |
| E24 | The same, for a field that means something to us | the trap is sprung by any value in it, but for the false of a box in JSON that nobody ticked (lead, 2026-12-30). `_redirect`, `_sent` and our other names: the first, as before. A chosen field: each value is judged by its kind; one that is wrong refuses the message. An address, in `email` or a chosen field of the kind Email, is no row of boxes: the first that is not empty counts and is kept, the later ones do nothing, so that no website loses a message by the update (lead, 2026-12-29). An optional address sent as ["", "call me"] is kept empty, and the message is taken. A block rule looks at each value of a joined field as well as at what is kept, as it looks at every field |

## 5. Risks

| Risk | How we'll know | Then |
|---|---|---|
| A way round "a person turns it on" | a test over every tool and every place that can hold an address; the strict review tries it as an attacker | the general form is closed, not the case |
| A tag makes a step run twice, or never | the played stops of phase 4, with tags | as there |
| Lists get slower by tags | 50,000 messages with three tags each, against today | an index, or the counts are kept |
| A skill works in our test and not with an agent | each of the three is done by a real agent on a throwaway install | the skill's words change |
| Too many tools confuse an agent | the same | tools are joined |

## 6. Decisions

| Decision | Choice | Who |
|---|---|---|
| A new place set by an agent | off until a person turns it on | (owner, 2026-12-29) |
| JSON | yes, simple fields | (owner, 2026-12-29) |
| A link that visitors get, set by an agent | waits too | (default) |
| Tags | typed freely, one spelling | (default) |
| Older messages and new steps | never run | (default) |
| What an agent may change where messages came in | only add | (default) |

## 7. Still open

Nothing.
