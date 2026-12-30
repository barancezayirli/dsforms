# After a submit — Steps, freebie, ready-made form, fields, leaving a list — Product Spec

**ID:** ACT
**Phase:** 4
**Status:** Approved (owner, 2026-12-25). **Scope:** what a form can do with a message once it passed the spam check, what a visitor gets back, and how a form is made without writing one. Defines desired behaviour, not implementation.
**Related:** `specs/groundwork.md`, `specs/organizations.md`, `specs/payments.md`, `design/batch-3/`, `design/batch-5/`, `designs/phase-4-after-a-submit.md`

## 1. Purpose
A form can tell one address, one webhook and one page today, and when a notice fails nobody learns of it. People want the person in their CRM, their team told, and the visitor to get what was promised. After this phase a form has a list of steps, each message shows what every step did, a form can give something away, and somebody without a form of their own pastes one line.

## 2. Scope
### 2.1 In scope
- F36 steps, F37 Twenty, F38 webhook, Slack and Discord, F39 a waitlist, F40 what happened and trying again, F41 the freebie, F42 who got it, F43 the ready-made form, F45 no Formward name, F56 fields, F57 leaving a waitlist.
### 2.2 Out of scope
- Google Sheets (F63), connecting Slack with one click (F64), an own domain (F44): after launch.
- Steps only for a tag, and agents that set up steps (F47, F58): phase 5.
- Another CRM; conditions on what was written; a delay between steps; files that visitors send.

## 3. Definitions
- **Step:** one thing that happens after a submit: an email, Twenty, Slack, Discord, a waitlist, a webhook, or the page the visitor lands on.
- **Let in:** a message is in the inbox: on arrival, after "Not spam", or once a waiting one was freed.
- **Freebie:** a file or a link that a form gives to whoever fills it in.
- **Ready-made form:** a form we show, on somebody's site.
- **Trap field:** a field people don't see; whoever fills it is a bot.

## 4. Requirements
**Steps (F36, F38)**
- **R1.** Each form has its own list of steps, run from top to bottom for every message that is let in, whichever way it is, and for no other. (F36)
- **R2.** A step that fails holds up no other, and never the visitor. (F36)
- **R3.** Steps can be added, changed, put in another order, switched off, removed, and tested with a made-up message where there is something to test. (F36, F38)
- **R4.** An existing form does the same after an update as before, without anybody touching it. (F36)
- **R5.** Addresses and keys are never shown to somebody who may not change them, nor to an agent. (F36, F37, F38)

**What happened (F40)**
- **R6.** Each message shows what each step did, when, and why one failed. (F40)
- **R7.** A failed step is tried again by itself for some hours, and after that by a button. Nothing that worked is done again. (F40)

**Twenty (F37)**
- **R8.** A person who writes becomes a contact in Twenty, once, with a note for each message; what somebody wrote in Twenty is never overwritten. (F37)
- **R9.** The owner chooses which field goes where. (F37)
- **R10.** When Twenty no longer accepts the key, the owner sees it at once where they work, and everything that was missed can be sent later. (F37, F40)

**A waitlist (F39)**
- **R11.** A step puts the person on a waitlist, as if they had signed up there. (F39)

**Fields (F56)**
- **R12.** A form accepts any field, or only the chosen ones with their kinds; a message without a required one is refused, and the visitor reads which. (F56)
- **R13.** The trap field can be renamed. (F56)

**The ready-made form (F43)**
- **R14.** One line pasted into any site shows the form, with the owner's title, button and thank-you text, in light, dark or as the visitor has it. (F43)
- **R15.** It works with a keyboard and a screen reader, on a phone, and keeps what was typed when sending fails. (F43)

**The freebie (F41, F42)**
- **R16.** Whoever fills in the form gets the file or link on the thank-you page and by email. (F41)
- **R17.** No form can be used to flood a stranger with emails. (F41)
- **R18.** The owner sees who got it, how and when, and sends it again when an email failed. (F42)

**The Formward name (F45)**
- **R19.** The name is on the thank-you page, the ready-made form and the emails to visitors, or on none of them. (F45)

**Leaving a waitlist (F57)**
- **R20.** Every email to a waitlist lets its reader leave with one click, in the email and with the button of their mail program. (F57)
- **R21.** Who left gets nothing more from that list, until they sign up there again themselves. (F57)
- **R22.** An address outside of the organization can end the emails about a form's messages by itself. (F13, F57)

**Self-hosted and hosted**
- **R23.** A self-hosted install has all of this but R22, which it doesn't need, without a limit and without a word about plans. On hosted a plan says whether Twenty, the freebie and leaving the name off are in it; what isn't says so, and how to get it. (F31, F36, F41, F45)

## 5. Acceptance criteria
**Steps**
- **AC1.** `form.actions.none`, `form.actions.several`, `form.actions.off` and `form.actions.failing` match the design, without tags. (R1, R3)
- **AC2.** `form.action.pick` offers an email, Twenty, Slack, Discord, a waitlist, a webhook and a page, and no sheet. (R3)
- **AC3.** Each kind's own page, its errors and `form.action.worked` and `form.action.failed` match the design; Slack's page says step by step where its address comes from. (R3)
- **AC4.** Steps run in the order of the list; put in another order, the next message follows the new one. (R1, R3)
- **AC5.** With a first step that never answers, the other steps are done and the visitor has the thank-you page as fast as before. (R2)
- **AC6.** A held message runs no step; after "Not spam" each step runs once. (R1)
- **AC7.** A message that waited over a plan's limit runs each step once when it is freed. (R1)
- **AC8.** A form with an email address, a webhook and a page before the update has these three as steps after it, and a message brings the same as before. (R4)
- **AC9.** A step switched off does nothing for the next message, and is still in the list. (R3)
- **AC10.** A member, an agent and the file of an export never show the address of a webhook, Slack or Discord, nor a key. (R5)

**What happened**
- **AC11.** "What happened next" on an open message matches the design, with done, failed and waiting steps. (R6)
- **AC12.** A step that failed because the other side was away for ten minutes is done by itself afterwards. (R7)
- **AC13.** "Try again" does that step once more and no other. (R7)
- **AC14.** The service is stopped at any moment after a message was let in; after the next start each step was done, or says why not; only one that was being handed over at that very moment may have gone out twice. (R1, R7)

**Twenty**
- **AC15.** `connect.twenty.off`, `.on`, `.lost` and `.fields` match the design, and say where the key is made in today's Twenty. (R9, R10)
- **AC16.** A new person's message makes one contact with name, address, company and a note. (R8, R9)
- **AC17.** A second message of the same person adds a note, fills what was empty and changes nothing else. (R8)
- **AC18.** A message whose saving was cut off in the middle makes no second contact, note or company when it is tried again. (R8, R7)
- **AC19.** With a key that ended, the form, the page of Twenty and the message say so; after a new key one button saves all that were missed. (R10)
- **AC20.** Many messages at once stay under what Twenty allows, and all are saved. (R8)

**A waitlist**
- **AC21.** The person is on the list with a position and gets its confirmation email. (R11)
- **AC22.** Somebody who is on it already stays once; somebody who left it is not put back. (R11, R21)

**Fields**
- **AC23.** `form.fields.any`, `.list` and `.errors` match the design. (R12, R13)
- **AC24.** With chosen fields a message keeps only those. (R12)
- **AC25.** A message without a required field, or with a value of the wrong kind, is refused, and the visitor reads which field and why, on a page and in the answer to a script. (R12)
- **AC51.** A new form with "Give me a ready-made form" opens on it, and one with "I have my own HTML" on its address and code. (R14)
- **AC52.** A form's settings are in sections as drawn; saving one changes nothing in another. (R12)
- **AC26.** After the trap field was renamed, a bot that fills in the new name is caught, and the code to copy has the new name. (R13)

**The ready-made form**
- **AC27.** `form.embed.light`, `.dark` and `.copied` match the design, and the preview is the real form. (R14)
- **AC28.** The copied line on a page of another site shows the form, and a message sent there arrives in the inbox. (R14)
- **AC29.** `public.form` in all its states matches the design, in light and in dark. (R14, R15)
- **AC30.** After a failure to send, everything typed is still there. (R15)
- **AC31.** The form can be filled in and sent with a keyboard alone; errors are read out by a screen reader. (R15)

**The freebie**
- **AC32.** `form.freebie` in all its states matches the design; a file of 10 MB is taken and one of more is refused with its size. (R16)
- **AC33.** After a submit `public.thanks.file` or `public.thanks.link` gives the freebie, and it speaks of an email only when one is on its way. (R16)
- **AC34.** The email matches `email.freebie`, in light and in dark, with a plain text; its button gives the freebie. (R16)
- **AC35.** A held message shows the plain page and sends nothing; after "Not spam" the email goes out. (R16)
- **AC36.** The same address sent five times brings one email. (R17)
- **AC37.** A name with a web address in it is not in the email. (R17)
- **AC38.** `form.recipients.none`, `.filled` and `.failed` match the design; "Send again" sends one email to that person. (R18)
- **AC39.** A copy that was restored, and the file with everything, hold the freebie's file. (R16)

**The Formward name**
- **AC40.** `settings.branding` in all its states matches the design. (R19, R23)
- **AC41.** Switched off, the name is on no thank-you page, no ready-made form and in no email to a visitor; an install that was only updated shows none either. (R19)

**Leaving**
- **AC42.** `public.unsubscribe` in all its states, `waitlist.people` with people who left, and `waitlist.write` with their number match the design. (R20, R21)
- **AC43.** Opening the link changes nothing; the button on the page ends the emails. (R20)
- **AC44.** The button of a mail program ends them without a page, a question or a sign-in. (R20)
- **AC45.** Who left gets nothing of a sending that is under way, nor of the next one. (R21)
- **AC46.** "Join again", or signing up again, brings the person back in the old place. (R21)
- **AC47.** An outside address ends a form's emails by the link in one of them; the form's step says so. (R22)

**Both kinds of service**
- **AC48.** On hosted, a plan without Twenty, the freebie or the name shows each as not in the plan, with "See plans" for an owner; their steps are not run, and nothing is deleted. (R23)
- **AC49.** On hosted no step reaches an address inside our network, whichever way it is written or leads there. (R23)
- **AC50.** No page, email or tool of an install names a plan, and it runs every kind of step. (R23)

## 6. Decisions
- **D1.** Twenty is the first CRM. (owner, 2026-12-21)
- **D2.** Slack by a pasted address; connecting it with one click later. (owner, 2026-12-25)
- **D3.** Google Sheets later. (owner, 2026-12-25)
- **D4.** An own domain later, since it is complicated. (owner, 2026-12-25)
- **D5.** Everyone who gets a waitlist email can leave with one click. (owner, 2026-12-21)
- **D6.** A held message gets no freebie; after "Not spam" it goes out by email. (default)
- **D7.** One freebie email for each address and form. (default)
- **D8.** What a plan includes is set in Stripe, like its limits: Twenty, the freebie, no Formward name. (default)
- **D9.** Signing up again brings back who had left. A step of a form never does. (default)
- **D10.** A form can have several steps of one kind, but one for Twenty and one page, and ten in all. (default)
- **D11.** In Twenty only empty fields are filled, because a colleague may have corrected them. (default)
- **D12.** Without an address a message still becomes a contact in Twenty, a new one each time. (default)
- **D13.** The label in a ready-made form is the field's name with a capital letter and blanks for underscores. Whoever wants "How many" as a label calls the field that. (default)
- **D14.** With "Accept any field" the ready-made form asks for name, email and message. (default)
- **D15.** An install shows no Formward name until it is switched on, because an update must not change what visitors see. Hosted shows it until it is switched off. (default)
- **D16.** Taking an address off that is not part of the organization needs no account. (default)
- **D17.** A freebie's link works for 30 days. (default)
- **D19.** Who ends the emails to an outside address ends those of all forms of that organization. (default)
- **D20.** A script on somebody's own site can't read our answers, as today; the ready-made form is the way that can. (default)
- **D21.** Pictures that name things the app doesn't know are built without them: "from Boxworks" on an install, "at boxworks.example" in the emails. (default)
- **D23.** Going back to the version before keeps each form's first email address, webhook and page working. (default)
- **D24.** A restored copy sends nothing by itself; what had not gone out can be sent with "Try again". (default)
- **D25.** The channel of a pasted Slack address is not shown, because the address doesn't tell it. (default)
- **D26.** A link as a freebie can have a name, which the page shows; without one it shows the address. (default)
- **D27.** With a freebie, a visitor whose message was held can tell, because it isn't on the page. (default)
- **D28.** On an install the emails to visitors carry the form's name at the top, because an install has no name of its own. (default)
- **D22.** Not drawn yet, and shown in pictures before they are built: the page of a refused message with its fields; "You are back on the list"; ending emails to an outside address; "Move up" and "Move down" for steps and fields; the button that tries all that Twenty missed; the freebie in a ready-made form; the field for a link's name. (default)
- **D18.** The picture of the invalid link says "answer that email"; it says "ask the people who sent it" instead, because nobody may be reading the answers. (default)

## 7. Open questions
None.
