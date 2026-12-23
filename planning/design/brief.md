# Formward: design brief

Status: the look and batch 1 are approved (owner, 2026-12-21: "Yep, it looks good. Go for it."). Batches 2 to 6 are drawn with the designer's picks (owner, 2026-12-21: "Go for your recommendation for your all batches"). The picks are listed in "Batches 2 to 6" below.
Features: [`../features.md`](../features.md). Every screen: [`screens.md`](screens.md). To open them all: [`sketch/`](sketch/README.md).

## What we're designing

Formward collects what people type into the forms on your website. You point any HTML form at Formward; it stores each submission, keeps spam aside, tells you, and passes it on. It is open source: people run it on their own server, or use the hosted version.

**It has a new name.** Until now it was called dsforms, with a dark purple admin.

**Who uses it**

| Who | How often | What they want |
|---|---|---|
| A developer or freelancer with a few client sites | sets a form up once, then looks weekly | copy an address, know it works, forget it |
| A small business owner | daily, often on a phone | read what came in, answer it, miss nothing |
| Someone running their own server | when something is wrong | see at once whether it works, and why something was held |

None of them is trained on it. Many come from an email that says "you have a new submission", read it, answer, and leave.

**What stays:** the menu and its places, the parts of every screen, the addresses of the pages, what is stored, and what each action does. **What changes:** the look, and the new parts on the feature list.

**What we need back:** one design system in light and dark, and every screen and state below.

### The words

Use these words on screen, always the same ones.

| Word | Meaning |
|---|---|
| Form | one place that collects submissions; it has a name and an address |
| Submission | one thing a visitor sent |
| Inbox | the accepted submissions of one form |
| Held | kept aside by the spam check; nothing is thrown away |
| Quarantine | where held submissions wait, for 30 days |
| Reason | why one was held, with its points; the points add up to its score |
| Threshold | the score at which one is held |
| Not spam | give it back to the inbox, and send the notifications it missed |
| Filter rule | always block or always allow an address, a domain or an IP address |
| Tag | a label on a submission, such as "sales lead" |
| Action | what happens after a submission is accepted, such as saving the person in a CRM |
| Organization | hosted only: the people who share forms |

## Look and feel

**Chosen by the owner, 2026-12-21.** Soft paper, blue ink. The styles are in [`formward.css`](formward.css), laid over today's `static/app.css`. Pictures are in `batch-1/` to `batch-6/`: one per state, named as in `screens.md`, and `-phone` for the phone.

**How it was made, and how a later screen is made:** by restyling the real, running app. Every screen keeps the parts it has today, and gains only what [`../features.md`](../features.md) lists. An idea that is not on the list is a question for the owner first.

The owner's words that led here: "maybe like a paper design", "more smooth and more rounded stuff, and a bit more inky", "this is too much boxy", "different styling for the stats", "something like a light blue".

| Quality | On these screens |
|---|---|
| Paper | A light grey page with white sheets on it. A soft shadow holds a sheet up; no outlines around it. |
| Round | Sheets have a 24 px corner. Buttons, tags, the menu and search are fully round. |
| Ink | Text and the main button are a deep sea blue, never black and never purple. |
| Light blue | The one colour. It marks what is new, picked or counted. Numbers and links use a deeper shade, so they can be read. |
| One style for numbers | Every row of numbers, on every screen: label, number, short note, in one white sheet. |
| Meaning in words | A colour never says something alone: an unread message also says "new", a failed action says "action failed". |

| Colour | Light | Dark |
|---|---|---|
| Page | `#f2f4f4` | `#0b171f` |
| Sheet | `#ffffff` | `#12232e` |
| Text | `#102a3b` | `#e8f1f6` |
| Quiet text | `#5a707c` | `#9ab0bc` |
| Blue for numbers | `#0c72b8` | `#74c4f7` |
| Main button | `#12374f` | `#8ccdf6` |
| Accepted, in charts | `#56b0ea` | `#4aa3de` |
| Held, in charts | `#1d5375` | `#d3e9f6` |

**Type:** Inter, the font the app already ships. **Icons:** Phosphor, as today.

**Light and dark** are both designed. The app follows the device.

**On a phone,** a list is a list: who, when, two lines of the message, then the tags. No table to push sideways. An opened held message shows above the list, where the person is looking.

**Tags** are quiet grey, so "new" stays the only blue label in a list. One set by an agent says "by agent".

**What the actions did** is a short list on the message, called "What happened next": each step with when it ran, and "Try again" on one that failed.

**Motion:** small, and only to show where something came from or went. With reduced motion, only the end state.

**Not this:** purple, orange, a green and yellow mix, outlines around everything, glows, timelines, boards, or anything that needs explaining.

### To fix when it is built

- The small charts on Overview showed the same line for Submissions, Unread and Waitlist (`internal/handler/overview.go:173`). The new look leaves them out.
- On a phone, tapping a held message changed a panel far below the list, out of sight (`static/app.js:231`).

## Design constraints

| What | The fact | Read in |
|---|---|---|
| Kind of app | pages made by the server, a little plain JavaScript, no component library | `templates/`, `static/app.js` |
| Without JavaScript | every screen and every action still works; a panel over a list is also a page of its own | `static/app.js:4` |
| Fonts and icons | shipped with the app, never from another site; free to redistribute | `main.go:303` |
| Font today | Inter, one variable file; another one is fine, two families at most | `static/app.css:26` |
| Icons today | Phosphor; stay with one set | `templates/icons.html` |
| Widths | design at 1280 and 390; also check 768 and 320 | today's steps: `static/app.css:750`, `:765` |
| Rows on a page | 25, 50 or 100 | `internal/handler/pagination.go:12` |
| Size of a submission | up to 64 KB, so a message can be very long; any number of fields, with any names | `main.go:327` |
| Languages | English now, others later: a label can be 40% longer | F59 |
| Accessibility | WCAG 2.2 AA: text 4.5 to 1, parts and icons 3 to 1, everything by keyboard, visible focus, 44 px targets on a phone | today's smallest labels reach only 3.5 to 4.1 |

A submission comes from a stranger. It is always shown as plain text, never as formatting or as a link to click, and the design must make it impossible to mistake their words for ours.

### Example content

Use this, or things like it. No lorem ipsum.

**Forms:** Contact · Quote request · Spring open day 2027 · Job applications, warehouse and logistics (night shift)

| From | Email | What they wrote |
|---|---|---|
| Jane Doe | jane@example.com | Loved the article. Do you take on small projects? |
| Mehmet Yılmaz | mehmet@example.net | Hi, we need about 400 printed boxes by the end of March. Can you send a price for two sizes, and is delivery to Izmir included? |
| *(no name)* | info@example.org | Call me back |
| Maria-Magdalena Konstantinopoulou-Fitzgerald | m.konstantinopoulou-fitzgerald@example.com | *(a letter of 600 words, with empty lines)* |
| *(no name, no email)* | | rating: 5 · visit_date: 2027-02-14 · would_recommend: yes |

**Held:** Marketing Bot, 203.0.113.7, score 15, threshold 6

| Reason | Points | Where | Matched |
|---|---|---|---|
| Link markup | +6 | message | `[url=` |
| Keyword hit | +5 | message | `backlinks` |
| Multiple raw URLs | +4 | message | `http://` |

**Held, but real:** Jane Doe, score 6, one reason: Link markup, because a link was pasted with its code.

**All the reasons:** Link markup, Keyword hit, SQL probe, Gibberish token, URL in a name field, Multiple raw URLs, Repeat submissions from this IP, Blocked by a filter rule, Marked as spam by hand.

**Sizes:** nothing · 1 · 26 unread · 4,812 in all · 128 held.

## The map

Today's menu stays.

| In the menu | Screens |
|---|---|
| Overview: Home | `home.overview` |
| Collect: Forms, Waitlists | `forms.list`, `forms.inbox`, `forms.message`; waitlists in `screens.md`, batch 5 |
| Moderate: Quarantine, Filter rules | `spam.quarantine`, `spam.rules` |
| System, self-hosted: Users, API tokens, Agent skills, Settings, Backups | batch 4 |
| System, hosted: Organization, Members, Plan, API tokens, Agent skills | batches 2 and 4 |
| At the top, on every page | `search.results` |
| Outside the menu | `auth.signin`, `error.pages` |

On hosted, the switch between organizations sits at the top of the menu.

## Every screen and state

The numbers are the names of the frames: `forms.list.1` and so on. Every one is designed in light and dark, at 1280 and at 390, unless it says otherwise.

### `shell.nav`: the frame around everything

Get to any place in one step, and see what waits. It holds the places, the counts (unread, held), search with its shortcut (⌘K or Ctrl K), who is signed in, and sign out.

1. Open, at 1280, with 26 unread and 8 held
2. Narrow, for a small laptop or tablet
3. Phone, closed
4. Phone, menu open
5. Nothing waiting: no counts
6. Hosted: the current organization, and the switch to another
7. A long organization name and a long user name
8. Warning that stays: "The default password is still in use." with "Change it now"
9. A notice after an action: "Submission deleted." It must be seen, and it must not cover the next action
10. A notice about a problem: "Your changes were not saved. Try again."
11. Warning on top of a page: "Some data could not be loaded, so counts here may be wrong or missing."

### `shell.parts`: the parts

The design system as one sheet. Each part normal, hover, focus, pressed, disabled, and with an error where it can have one.

1. Buttons: main, normal, quiet, dangerous, icon only, busy
2. Fields: text, long text, password with strength, email, choice, pick one, tick, switch, search, file; each with label, help and error
3. A list row: unread, read, picked, hover, focus, and on a phone
4. A table that becomes a list on a phone
5. Tags and counts: neutral, needs attention, good, problem, and one a person made
6. A panel over the page, and a menu
7. Confirming something that can't be undone: "Delete this form and its 4,812 submissions? This can't be undone."
8. An empty place: what goes here, and the one thing to do
9. A box to copy from: an address, and some code
10. Pages: first, middle, last, and how many rows
11. A chart: its colours, its lines, hover, no data
12. Loading, only where the wait can be longer than a moment

### `auth.signin`: sign in

1. Self-hosted: user name and password
2. Hosted: email and password, "Forgot your password?", "Create an account"
3. Wrong: "Invalid username or password."
4. Locked: too many wrong tries, wait 15 minutes
5. Signed out here, but not fully: "The session could not be ended on the server. Sign in and change your password to end it."
6. Signing in to connect an app: you come back to the app's request after it

### `home.overview`: is anything waiting?

The first screen of the day. First what needs you (unread, held), then how things are going (submissions over 7, 30 or 90 days, accepted beside held), then the details: the latest submissions, each form's numbers, the most common spam reasons, and who is sending too fast.

1. A normal day: 26 unread, 8 held, 30 days
2. A clear morning: nothing unread, nothing held
3. The first day: no form yet. The way to the first submission: create a form, put it on your site, send a test
4. Forms, but nothing has arrived
5. 7 days, and 90 days
6. A busy place: 40 forms, thousands of submissions
7. Some numbers could not be read: shown as unknown, never as zero
8. Someone sending too fast is being slowed down

### `forms.list`: all forms

For each form: its name, where it notifies, total, unread, held, and whether it is getting anything lately. Ways to its inbox, its settings and a new form.

1. Four forms
2. No form yet
3. One form
4. Forty forms
5. Very long names; a form that notifies nobody
6. Hosted, form limit reached: says so before you start making one

### `forms.inbox`: one form's submissions

Go through what came in. Each row: who, the start of what they wrote, tags, when, and whether it is new. Also the form's name, a way to its settings, export, mark all read, and how many are held.

1. A mix of read and unread
2. Nothing yet: "Paste the snippet into your site", with a way to it
3. Everything read
4. Some picked: how many, delete
5. All on this page picked
6. Delete the picked ones: confirm
7. Filtered by a tag; the filter finds nothing
8. Rows without a name, without an email, and with only odd fields
9. A row with hidden text in it: "Contains hidden instructions"
10. A row where an action failed
11. The held count could not be read
12. Page 3 of 193

### `forms.message`: read one submission

At 1280 it can open beside or over the list; it is also a page of its own. What they wrote comes first. Then reply, delete, tags, next and previous. Then, quieter: when, from which IP address, the spam check, and what the actions did.

1. A normal one: name, email, message
2. A letter of 600 words
3. Fields only: no name, no email, no message. No reply button, and it says why
4. Many fields: 24, some long, some empty
5. As a page of its own
6. The first and the last one: nothing newer, nothing older
7. Spam check passed, with its score
8. Was held, then given back: the reasons stay as a record
9. The reasons could not be read
10. Hidden instructions found: "This submission contains text meant for an AI agent. It was removed before any agent saw it. Below is exactly what was sent.", with the lines
11. Tags: none, three, adding one, one set by an agent
12. Actions: all done
13. An action failed: which, why, "Try again"; trying; done
14. A freebie was sent, and to whom
15. Delete: confirm

### `search.results`: find it

In every form, in every field, in accepted submissions only.

1. Nothing typed yet
2. Results from several forms
3. Nothing found
4. Typing on a phone

### `spam.quarantine`: was one of these real?

Two jobs, both fast: spot the real one among the junk, and clear the rest. For each: who, the reasons, the score, the form, and how long it has waited. For the open one: what they wrote, next to the reasons (F61), and the actions "Not spam", "Delete", "Block this sender", "Block this IP address", "Always allow this sender", "Report a mistake".

1. Eight held, one open
2. None open
3. Nothing held: "Quarantine is clear."
4. A real one that scored exactly the threshold
5. One far over the threshold, with five reasons
6. Held by a filter rule; marked as spam by hand
7. Some picked: put them back, or delete them
8. Empty the quarantine: confirm, with the number
9. After "Not spam": it is back in the inbox, and the notification went out
10. After "Not spam", but the email could not be sent
11. Close to being deleted: 28 of 30 days
12. The reasons could not be read
13. On a phone: list, then one, then back
14. 128 held

### `spam.rules`: teach the filter

Always block, always allow, my own spam words, and how strict to be. Next to each choice, what it means in real life.

1. Filled: 12 blocked, 3 allowed, 6 words; how often each block rule was used
2. Nothing yet
3. Adding a rule: an address, a domain, an IP address, a range
4. A wrong value: what is wrong with it
5. A rule that can never match: which one, why, and what to do
6. An allow rule with its note: "Long-time customer, was held in May"
7. How strict: Lenient 9, Balanced 6, Strict 4, and what each lets through

### `error.pages`

1. Page not found, inside the app
2. Page not found, for a visitor whose form address no longer exists: they don't know what Formward is
3. Something went wrong

## Key flows to prototype

1. **Answer someone, on a phone:** from the email, to the submission, reply, the next one.
2. **Rescue a real one:** Overview says 8 held → quarantine → open → "Not spam" → always allow this sender.
3. **Clear the junk:** quarantine → look through 8 → delete them all.

## Batches 2 to 6

The states are in [`screens.md`](screens.md) and the pictures show each one. These are the picks behind them. A pick is easy to change until its phase's plan is approved.

| About | The pick |
|---|---|
| Roles | An owner can do everything, the plan and deleting the organization included. An admin: forms, waitlists, people and settings. A member: read, answer and tag. |
| How long a link works | Verify an email: 24 hours. New password: 1 hour. Invite: 7 days. Export: 7 days. |
| A payment that failed | Everything keeps working. We try again after a week. After two weeks the organization goes to the free plan, and nothing is deleted. |
| A limit | One blue box, the same everywhere: which limit, what still works, "See plans". Someone who can't upgrade is told who can. |
| A form's settings | Seven sections: Basics, Connect, Fields, Spam, After a submit, Freebie, Ready-made form. |
| After a submit | One list from top to bottom, for the email and the page the visitor lands on too. If one step fails, the next ones still run. Each step runs for every message or only for a tag. |
| Steps to pick from | An email, Twenty, Slack, Discord, a sheet (Google Sheets), a waitlist, a webhook, a page. |
| Freebie | A file up to 10 MB, or a link. |
| Your own domain, branding, data | Sections of the organization's settings on hosted. Branding is under Settings when self-hosted. |
| Usage data (self-hosted) | Off until you turn it on. It sends the version, how many forms and messages, and which features are on. The page shows exactly what was sent. |
| Emails | One layout, light and dark, one button. Our name at the top of our emails; your organization's name at the top of what your visitors get. |
| Website | Its own layout, the same colours and type, real pictures of the app. The legal pages are a layout only; their text is written before launch. |

**Made up, on purpose:** every price, limit and list of what a plan includes. The real ones are not in this repository.

**Still to decide:** whether a held message counts towards the limit, and whether plans can be paid yearly.

## Design system, copy and accessibility

**Tokens**, for light and dark, in `formward.css`: background, raised surface, border, text (normal, quiet), accent, on accent, good, warning, problem, focus; type sizes; spacing; corners; shadows; motion. Every text and background pair with its contrast written beside it.

**Copy:** plain English, short, no jokes. Buttons say what they do ("Delete submission", never "OK"). A problem says what happened, then what to do. No exclamation marks. Name the thing, not the technology.

**Accessibility:** the table in Design constraints. Also show the focus order of the inbox, the open submission and the quarantine.

## Deliverables

| Priority | What |
|---|---|
| 1 | The design system (`shell.parts`) with its styles |
| 1 | `forms.inbox`, `forms.message`, `spam.quarantine`, `shell.nav`, `home.overview` |
| 2 | `forms.list`, `spam.rules`, `search.results`, `auth.signin`, `error.pages` |

One file for the design system, one per place, each frame named with its number.

**Also part of the look:** a word mark and a small icon for Formward, clear at 16 px. The colours and type must also suit the website and the emails (batches 2, 3 and 6).

### What the design replaces

For the build, not a starting point: `base`, `icons`, `home`, `dashboard`, `form_detail`, `submission_detail`, `search`, `quarantine`, `rules`, `login`, `404` and `500` in `templates/`, and `static/app.css`.
