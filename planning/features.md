# Features

What a person can do with Formward: everything dsforms does today, and everything the next version adds. Numbers never change. `FW-n` is the requirement on the maintainer's board a feature comes from.

Every feature is in the self-hosted version, with no limits, unless it says **hosted only**. On the hosted version, an organization's plan decides which ones it gets.

## Built today

### Collecting
- **F1** Form endpoint: point any HTML form at a URL and every field it sends is stored, whatever the fields are; ask for JSON and get JSON back instead of a redirect.
- **F2** After a submit: visitors land on the form's own page, on another page of the same site chosen by the form, or on a built-in thank-you page.
- **F3** Forms: create, edit and delete forms, see totals, unread and held for each, and copy a ready snippet for the site.
- **F4** Protection at the door: a hidden trap field for bots, a limit on submissions per address, and a check that the email address is correctly written.

### Reading
- **F5** Overview: messages over 7, 30 or 90 days, accepted beside held, the top spam reasons, who is being rate limited, each form's numbers and the latest messages.
- **F6** Inbox per form: read messages one after another, mark all read, reply from your own email program, delete one or many, and choose how many show per page.
- **F7** Search: find a message across every form, from anywhere with a keyboard shortcut.
- **F8** Export: download a form's messages or a waitlist's signups as CSV, safe to open in a spreadsheet.

### Spam
- **F9** Quarantine: suspicious messages are held for 30 days, never dropped, each with its score and the reasons; restore one or several (their notifications are then sent), delete one or several, empty the quarantine, or report a false positive.
- **F10** Filter rules: block an email address, domain, IP address or range, always allow an email address, and add your own spam keywords; block or allow a sender straight from the quarantine, and see rules that can never match.
- **F11** Sensitivity: set how strict the filter is, for everything or for one form.
- **F12** Quarantine digest: a daily email about what is held.

### Being told
- **F13** Email notifications: get an email for each new message. On the hosted service an address outside of the organization confirms it once.
- **F14** Webhooks: send each message to Slack, to Discord or as JSON to any address, and test it from the form's settings.

### Waitlists
- **F15** Waitlists: collect signups by email, each with a position; joining twice returns the same position. Remove a signup.
- **F16** Confirmation email: write what each new signup receives, with their name, email and position filled in.
- **F17** Broadcast: email everyone on a waitlist, watch sent, pending and failed, and have it retry and resume after a restart. Each email names a postal address, which the hosted service asks for.

### Running it
- **F18** Users: add and remove people who can sign in, and change your own password, which signs out every device; a warning shows while the default password is in use.
- **F19** Sign-in protection: repeated wrong passwords lock the sign-in for a while.
- **F20** Backups: download and restore everything; access tokens and sign-ins are left out, and a failed restore puts the original back.
- **F21** Command line: manage users, access tokens and backups from inside the container.
- **F22** One small image to run, with one data file: a health check, and settings by environment variable.

### Agents
- **F23** MCP: an AI agent can list, read and search messages, mark them read or as spam, delete them, look through and empty the quarantine, see statistics, and list and add block rules.
- **F24** Access tokens: give an agent only some permissions, only some forms and an expiry date, see when it was last used, and revoke it at any time.
- **F25** Connect with sign-in: an app asks for access on a page you approve, and you can disconnect it.
- **F26** Protection from hidden instructions: text meant to trick an agent is removed before the agent sees a message, and shown to you on the message; visitors' IP addresses are kept from agents unless you allow it.

## New in Formward

### Phase 1: groundwork
- **F27** Formward: the product has its new name and look everywhere, and an existing dsforms install upgrades to it with its data, form addresses, tokens and settings. (FW-1, FW-5) · screens: every existing one, redesigned
- **F61** Read a held message: in the quarantine, see what the person wrote next to the reasons it was held. (owner, 2026-12-21) · screens: the quarantine

### Phase 2: organizations and plans (hosted only)
- **F28** Sign up: create an account, accept the terms, verify the email address and reset a forgotten password. (FW-2) · screens: sign-up, verify email, forgot password, reset password
- **F29** Organizations: own forms and messages as an organization, kept apart from every other one, its agents' access included; belong to several and switch between them. (FW-3) · screens: create, switch, settings
- **F30** Members: invite people as owner, admin or member, change their role and remove them. (FW-3) · screens: members, invite, accept an invite, invite email
- **F31** Plans: what an organization gets is a set of limits and features, changed at any time without a release, with exceptions for one organization. (FW-3) · screens: plan and usage
- **F32** Over a limit: see which limit was reached and how to upgrade; new messages over the submission limit are kept for a month. (FW-3) · screens: limit reached, messages waiting for an upgrade, warning email
- **F33** Account emails: verify, reset, invitation and limit emails, all in the Formward look. (FW-2, FW-3) · screens: one layout for all

### Phase 3: payments (hosted only)
- **F34** Paying: upgrade, downgrade and cancel, see invoices, and fix a failed payment. (FW-2) · screens: choose a plan, billing and invoices, payment failed
- **F35** Your data: export everything an organization has, delete the organization, and delete your own account. (FW-2) · screens: export, delete an organization, delete your account
- **F62** Extras: add something to any plan for its own monthly price; emails about new messages and to waitlists are the first. (owner, 2026-12-24) · screens: extras on the plan page, a form without email

### Phase 4: after-submit actions
- **F36** Actions: choose what happens after a submit, per form, one step after another, the page visitors land on included, only for messages that pass the spam checks. (FW-10) · screens: a form's actions, add and edit an action
- **F37** Twenty: save the person as a contact in Twenty CRM. (FW-10) · screens: connect Twenty, choose what goes where
- **F38** Send it on: to a webhook, or to Slack or Discord by an address you paste. (FW-10) · screens: part of F36, with the steps to get the address
- **F39** Add to a list: put the person on one of your waitlists. (FW-10) · screens: part of F36
- **F40** Action history: see on each message which actions ran and which failed, and retry one. (FW-10) · screens: history on a message, retry
- **F41** Freebie: give a file or a link to whoever fills in the form, on the thank-you page and by email. (FW-4) · screens: freebie setup, thank-you page with the freebie, freebie email
- **F42** Who got it: see who received the freebie. (FW-4) · screens: recipients
- **F43** Embeddable form: paste a ready-made form into a site, with no form of your own to build. (FW-10) · screens: embed setup with a preview, the form itself with its error and thank-you states
- **F45** No Formward branding: take the Formward name off the thank-you page, the embedded form and the emails. (FW-3) · screens: a setting
- **F56** Field rules: choose which fields a form accepts and which are required, and rename the trap field. (issue #30) · screens: a form's fields
- **F57** Unsubscribe: everyone who gets a waitlist email can leave the list with one click, and is not emailed again. (owner, 2026-12-21) · screens: you have unsubscribed, unsubscribed people in a waitlist

### Phase 5: tags and agent skills
- **F47** Tags: see and filter messages by tag, set by a person or an agent, and run an action only for some tags. (FW-11) · screens: tags on a message, in the inbox and in an action
- **F58** More for agents: create and edit forms, set a form's actions and tag messages through MCP, within what the token allows. (FW-11) · screens: the new permissions on a token and on the approval page
- **F65** A form takes JSON too, with simple fields, from a page on any site. (owner, 2026-12-29)
- **F48** Skill, spam that learns: an agent reviews the quarantine, suggests block rules with a reason, and adds the ones you agree to. (FW-11)
- **F49** Skill, sorting by intent: an agent tags each message, such as sales lead or support. (FW-11)
- **F50** Skill, forms built by an agent: describe a form and get it with its actions and freebie set up. (FW-11)

### Phase 6: ready to launch
- **F51** Website: what Formward is, plans, self-hosted beside hosted. (FW-1, hosted only) · screens: landing, pricing, self-hosted or hosted
- **F52** Legal pages: terms, privacy, acceptable use and, if needed, cookies, for the hosted service, linked from the website and the app. (FW-8, hosted only) · screens: one layout for all
- **F53** Analytics: the service owner sees how people find and use the hosted version, never what is in a submission; a self-hosted install sends nothing unless its owner turns that on, and then a few numbers a week. (FW-7) · screens: a setting for self-hosted
- **F54** Running the service from an agent: only the service owner can find, suspend and restore organizations, give one other limits, see how the service is doing and stop misuse, with every action logged. Deleting needs a person's yes on a page. Plans and prices are made in Stripe (owner, 2026-12-30). Each night what was paid is compared with what each organization has. (FW-9, hosted only) · screens: what a suspended organization sees

### After launch
- **F55** Lifetime deal: redeem a code for a plan that does not expire. (FW-6, hosted only) `[later]` (owner, 2026-12-21) · screens: redeem a code
- **F59** Other languages: use the app in your own language, starting from the work in pull request #31. (PR #31) `[later]` (owner, 2026-12-21) · screens: choose a language
- **F46** Switch from Formspree: change one URL and the form keeps working, with the common options read the same way. (FW-12) `[later]` (owner, 2026-12-28) · screens: guide on the website
- **F60** Switch from other form services: the same one-change switch as F46, for the most used ones first. (FW-12) `[later]` (owner, 2026-12-21) · screens: a guide each
- **F44** Your own domain: serve an organization's forms from its own domain. (FW-3) `[later]` (owner, 2026-12-25) · screens: add and verify a domain
- **F63** Google Sheets: a row in a sheet for each message. (FW-10) `[later]` (owner, 2026-12-25) · screens: connect a sheet
- **F64** Connect Slack: allow it with one click and pick a channel, instead of pasting an address. (FW-10) `[later]` (owner, 2026-12-25) · screens: connect Slack
