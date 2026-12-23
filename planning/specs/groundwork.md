# Groundwork — New name, new look, safe upgrade — Product Spec

**ID:** GRD
**Phase:** 1
**Status:** Approved (owner, 2026-12-21). **Scope:** dsforms becomes Formward in name and look, and an existing install upgrades to it without losing anything. Defines desired behaviour, not implementation.
**Related:** `planning/design/brief.md`, `planning/design/screens.md`

## 1. Purpose

The product is called dsforms and has a dark purple admin. It becomes Formward: a new name, and a look that is easier to read, in light and dark. The people who already run dsforms must get this by upgrading as usual, and find everything where they left it.

## 2. Scope

### 2.1 In scope
- the new name wherever a person, a visitor or an agent meets the product
- the new look on every screen the app has today, and on the emails it sends today
- an upgrade that keeps data, form addresses, tokens and settings
- reading what a held message says (F61)
- problems found in today's app while planning: charts on Overview that show the wrong line; a held message that opens out of sight, or not at all from the second page of the quarantine; waitlist emails that go out with "{{name}}" in them; actions that need JavaScript

### 2.2 Out of scope
- organizations, sign-up, members, plans and payments: phases 2 and 3, hosted only
- tags, actions, freebies, ready-made forms, own domain, branding, unsubscribe: phases 4 and 5
- the new website and new prices: phase 6. The page we have today gets the new name only
- renaming the repository on GitHub: the owner does it on release day

## 3. Definitions
- **Existing install:** a copy of dsforms, version 1.3.0, or 1.1.0, the newest one published as an image, with data in it.
- **Old name:** "dsforms" or "DSForms", in any spelling.
- **Held message:** a submission the spam check keeps in the quarantine.
- **The look:** `planning/design/brief.md`, "Look and feel".
- **Match the design:** the screen shows what the brief says for that state, in the look; where there is a picture, it matches the picture. Parts of later phases (tags, actions, plans, organizations, skills, unsubscribe) are left out.

## 4. Requirements

**The name**
- **R1.** Every page, email, chat notification, command, guide and answer to an agent that names the product says Formward. (F27)
- **R2.** The old name stays only where an existing install depends on it, or where history is told. (F27)

**The upgrade**
- **R3.** An existing install that takes the new version with its settings untouched has all its forms, submissions, held messages, waitlists, users, filter rules and settings. (F27)
- **R4.** Form and waitlist addresses, access tokens and connected apps made before the upgrade keep working. (F27)
- **R5.** The app never starts empty beside data from an existing install. (F27)
- **R6.** The commands an existing install runs, in a schedule or by hand, keep working under the old command name. (F27)
- **R7.** Each release is published under the new image name and under the old one. (F27)
- **R8.** A backup made by dsforms can be restored in Formward. (F27)
- **R9.** A guide says how to upgrade, what changes that a person may notice, and how to go back. (F27)

**The look**
- **R10.** Every screen the app has today has the look, in light and in dark, and follows the device. (F27)
- **R11.** On a phone every screen fits the width, and a list is a list, not a table to push sideways. (F27)
- **R12.** Every screen meets WCAG 2.2 AA: contrast, keyboard, visible focus, target size on a phone. (F27)
- **R13.** Every action works without JavaScript. (F27)
- **R14.** The emails sent today have the look, and can be read as plain text. (F27)
- **R15.** No screen shows or links to something that is not built yet. (F27)
- **R16.** Every number and chart on Overview shows what its label says. (F27)
- **R17.** A visitor who uses the address of a form that no longer exists gets a page that says so, without needing to know Formward. (F27)
- **R22.** A form that a website sends as `multipart/form-data` (its own code with `FormData`, or a form with a file field) is taken as any other: its text is stored, its files are not. (F1)
- **R23.** The check for random letters leaves ordinary names and words alone, in the languages the app's visitors write, and still finds the random strings of real spam. (F1)

**Held messages**
- **R18.** An opened held message shows what the person wrote, next to the reasons it was held. (F61)
- **R20.** An action on a held message acts on the message that is open, from any page of the list. (F61)
- **R21.** A waitlist email to everyone fills in the name, email and position it offers, as the confirmation does. (F27)
- **R19.** On any width, opening a held message brings it into view. (F61)

## 5. Acceptance criteria

**The name**
- **AC1.** A search for the old name in the pages, emails, notifications, commands' help, guides and an agent's view finds it only in the places on the kept list. (R1, R2)
- **AC2.** An agent that connects sees a server called Formward. (R1)

**The upgrade**
- **AC3.** A database filled by version 1.3.0 opens in the new version with the same number of forms, submissions, held messages, waitlist signups, users and filter rules, and the same form settings. (R3)
- **AC4.** A form post to an address made in 1.3.0 is stored in that form. (R4)
- **AC5.** An access token made in 1.3.0 reads messages after the upgrade. (R4)
- **AC6.** An app connected in 1.3.0 renews its access after the upgrade without asking again. (R4)
- **AC7.** With no database path set, an install that has the old data file uses it. (R5)
- **AC8.** With no database path set, an empty new install creates a data file under the new name. (R5)
- **AC9.** With no database path set and both an old and a new data file present, the app refuses to start and says how to choose. (R5)
- **AC10.** When the data file is missing and the copy an interrupted restore set aside is there, the app refuses to start and names that copy, whether or not a path is set. (R5)
- **AC11.** The backup command of 1.3.0, as written in its guide, makes a backup in the new container. (R6)
- **AC12.** The server and every command use the same data file when no path is set. (R5, R6)
- **AC13.** A release builds one image and publishes it under both names. (R7)
- **AC14.** A backup downloaded from 1.3.0 is restored and its messages are there. (R8)
- **AC15.** Someone who follows the upgrade guide on a running container of 1.1.0, the newest published image, or of one built from 1.3.0, ends with Formward showing their messages. (R9)

**The look**
- **AC16.** `shell.nav` 1 to 5 and 8 to 11 match the design, with a long user name. (R10)
- **AC17.** `auth.signin` 1 and 3 to 6 match the design. (R10)
- **AC18.** `home.overview` 1 to 8 match the design. (R10)
- **AC19.** `forms.list` 1 to 5 match the design. (R10)
- **AC20.** `forms.inbox` 1 to 6, 8, 9, 11 and 12 match the design. (R10)
- **AC21.** `forms.message` 1 to 10 and 15 match the design. (R10)
- **AC22.** `search.results` 1 to 4 match the design. (R10)
- **AC23.** `spam.quarantine` 1 to 9 and 11 to 14 match the design. (R10)
- **AC24.** `spam.rules` 1 to 7 match the design. (R10)
- **AC25.** `error.pages` 1 and 3 match the design. (R10)
- **AC26.** Creating and editing a form, with its snippet, errors and delete, has the look, with every field, button and text it has today. (R10)
- **AC27.** `waitlist.list`, `waitlist.new`, `waitlist.settings`, `waitlist.people` (none, filled), `waitlist.write` (empty, errors, confirm) and `waitlist.sent` match the design. (R10)
- **AC28.** `settings.users`, `settings.newuser`, `settings.account` (self-hosted), `settings.tokens` (none, filled, made, off), `settings.newtoken` (empty, errors, no forms), `settings.approve` (normal, not trusted, errors) and `settings.backups` match the design. (R10)
- **AC29.** The built-in thank-you page matches `public.thanks` plain, without a Formward line at the bottom. (R10)
- **AC30.** A device set to dark shows every page dark, and one set to light shows it light. (R10)
- **AC31.** No page scrolls sideways at 320, 390, 768 and 1280 wide. (R11)
- **AC32.** At 390 wide, each entry of the inbox, the quarantine and every other list reads from top to bottom, with every action in view without scrolling sideways and at least 44 by 44 pixels. (R11, R12)
- **AC33.** On every page, text has a contrast of at least 4.5 to 1, and field borders and icons that carry meaning 3 to 1, in light and in dark. (R12)
- **AC34.** Reading, answering and deleting a message can be done with the keyboard alone, and the focus can always be seen. (R12)
- **AC35.** With JavaScript off, every action on the written list of the app's actions can still be done. (R13)
- **AC36.** `email.message` (few, many, long), `email.digest` (few, many) and `email.waitlist` (confirmation, broadcast) match the design, in light and in dark, without the parts of later phases. (R14)
- **AC37.** Each of these emails has a plain text version with the same information. (R14)
- **AC38.** What a visitor typed is shown in an email as text: the app adds no formatting, picture or link from it. (R14)
- **AC39.** The menu holds Home, Forms, Waitlists, Quarantine, Filter rules, Users, API tokens and Backups, and nothing else. (R15)
- **AC40.** Overview shows a chart only for a number it has a history of. (R16)
- **AC41.** A visitor's browser that posts to a deleted form gets the page of `error.pages` 2. (R17)
- **AC42.** A program that asks for JSON from a deleted form gets "not found", as today, now in JSON. (R17)
- **AC50.** A message and a waitlist sign-up sent as `multipart/form-data` are stored with the same fields, checks, spam rules and answers as the same post sent the classic way. (R22)
- **AC51.** With a file in the form, the message is stored without it and names the file as not kept; nothing of the file is written to the disk. (R22)
- **AC52.** Of a list of at least 300 real surnames, company names and words from at least ten languages, no more than 2 in 100 count as random letters, and no message made of them alone is held. Every real spam message in the tests is held as before. (R23)

**Held messages**
- **AC43.** An opened held message shows every field the person filled in, then the message, as an accepted one does. (R18)
- **AC44.** Text meant to trick an agent, in a held message, is pointed out as it is on an accepted one. (R18)
- **AC45.** At 390 wide, tapping a held message brings it to the top of the view. (R19)

- **AC46.** A message on the second page of the quarantine opens, and "Not spam" releases that one. (R20)
- **AC48.** Releasing a held message can be done with the keyboard alone. (R12)
- **AC49.** After something is saved, sent or deleted, the next page says so in one line. (R10)
- **AC47.** When an email with "{{name}}" in it goes to everyone on a waitlist, each person reads their own name. (R21)

## 6. Decisions
- **D1.** The look, in light and dark, because the owner chose it. (owner, 2026-12-21)
- **D2.** The quarantine shows the message. (owner, 2026-12-21)
- **D3.** An existing install keeps working: it upgrades in place with its data, form addresses, tokens and settings. (owner, 2026-12-21)
- **D4.** The data file of an existing install keeps its old file name, because moving a live database is a risk with nothing to gain. (default)
- **D12.** Our Compose file keeps the service name and the volume name, so that commands in a schedule keep working and nobody starts empty. (default)
- **D13.** Backups made by the command keep the start of their file name, for scripts that look for it. (default)
- **D5.** Everyone signs in once more after the upgrade, because the sign-in cookie takes the new name. (default)
- **D6.** New access tokens start with a new prefix; old ones stay valid as they are. (default)
- **D7.** The subject of the new-message email becomes "[Formward] New submission: …". Someone who filters on the old subject changes the filter; the guide says so. (default)
- **D8.** The buttons in the quarantine take the plain words of the design brief: "Delete", "Block this sender", "Block this IP address", "Always allow this sender", "Report a mistake". They do what they do today. (default)
- **D9.** Emails to visitors, and the thank-you page, get no "Made with Formward" line until it can be switched off (F45). (default)
- **D10.** A waitlist email has the waitlist's name at the top, because a self-hosted install has no organization name. (default)
- **D11.** Both images are published until the owner says to stop. (default)

- **D14.** The title of the new-message email is "<name> wrote to you" when there is a name and a text, else "A new message in <form>". Fields come in one order: name, email, then A to Z. (default)
- **D15.** That email shows the first 1,000 characters and 10 fields, as drawn, and says when there is more. Today it holds everything; the guide says so. It keeps the time and the IP address, on a quiet line. (default)
- **D16.** The daily quarantine email counts what is waiting, as today, lists the 50 newest, and uses the app's own words for the reasons. (default)
- **D17.** In a waitlist email, an address the owner wrote can be clicked; one a visitor typed can't. (default)
- **D18.** After "Not spam" the page says the notification is on its way. It does not wait to see whether the email arrived, so `spam.quarantine` 10 is not built. (default)
- **D19.** With JavaScript off, deleting happens at once, without a question, as today. (default)
- **D20.** Opening the address of a form or a waitlist, instead of posting to it, shows a visitor's page that says so, the same whether it exists or not. The pages for visitors may stand in a frame of a website. (default)

- **D21.** The words of the pictures are used, except where they are not true: a new password signs out the other devices, not this one. The page to approve an app keeps the full return address and the warnings it has today. (default)
- **D22.** A number that can't be read is shown as a dash, never as 0. (default)
- **D23.** Every place names the sender of a message by the same rule: the name field in any spelling, else the email, else what they filled in. (default)
- **D24.** Search shows the 50 newest and says when there are more. (default)
- **D25.** Forms sent as `multipart/form-data` are read in this phase, their text fields only. (owner, 2026-12-22)
- **D26.** A chosen file shows in the message as its name and "(file not kept)", so that the owner knows to ask for it. The text has the same limit as today; with files a post may be up to 10 MB, read past and never stored. A backslash in a field's name may be lost when a form is sent this way, because senders write it in two ways. (default)
- **D27.** An `email` field that is sent empty counts as no address: the message is taken. A wrong address is refused as before, and a waitlist still needs one. (owner, 2026-12-22)
- **D28.** The waitlist's answer to an address that is on the list already stays as it is, until a sign-up is confirmed by a link in a later phase. (owner, 2026-12-22)
- **D29.** The check for random letters is made less strict in this phase. (owner, 2026-12-22)

## 7. Open questions
- none
