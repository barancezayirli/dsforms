# Organizations and plans — Hosted: sign up, work together, see your plan — Product Spec

**ID:** ORG
**Phase:** 2
**Status:** Approved (owner, 2026-12-22). **Scope:** what the hosted service adds around the app: accounts, organizations, members, plans and limits. Payments are phase 3. Defines desired behaviour, not implementation.
**Related:** `design/brief.md`, `design/batch-2/`, `design/batch-4/`, `designs/phase-2-organizations.md`

## 1. Purpose
Formward works for someone who runs a server. Everyone else needs an account, a place that belongs to their company, and people to share it with. A plan says how much of it they get, and can change without a release.

## 2. Scope
### 2.1 In scope
- F28 sign-up, F29 organizations, F30 members, F31 plans, F32 limits, F33 account emails. The network rule for webhooks on the hosted service.
### 2.2 Out of scope
- Paying, choosing a plan on a page, export and delete of an organization, deleting an account (phase 3); own domain, branding, tags (phase 4, 5); legal texts, suspending, the owner's own agent tools (phase 6).
- Anything a self-hosted install would see.

## 3. Definitions
- **Account:** a person with an email and a password. **Organization:** what owns forms, messages, waitlists and rules. **Member:** an account in an organization, with a role.
- **Waiting message:** one that came after the month's limit. It is kept for a month and can't be read until the organization gets more.
- **Allowance for spam:** as many held messages a month as the plan has messages.
- **Month:** a calendar month in UTC.

## 4. Requirements
**Accounts (F28, F33)**
- **R1.** Anyone can make an account with an email and a password, and accepts the terms and the privacy policy; which version and when is kept. (F28, F33)
- **R2.** An account can be used after its email address is verified by a link. (F28, F33)
- **R3.** Someone who forgot the password chooses a new one through a link by email. (F28, F33)
- **R4.** A person signs in with their email, and can change the email and the password. (F28)

**Organizations and members (F29, F30)**
- **R5.** A person names an organization after signing up, can make more, belong to several, and change between them. (F29)
- **R6.** Nobody sees, changes or learns of anything in an organization they are not a member of; nor does an agent. (F29)
- **R7.** Owners and admins invite people by email with a role, change roles, take invites back and remove people. What each role can do holds on every page and for every agent. (F30)
- **R8.** An organization always has an owner. (F30)
- **R9.** An access token and a connected app belong to one organization, can do no more than the person who made them, and end when that person leaves. (F29)

**Plans and limits (F31, F32)**
- **R10.** What an organization gets is its plan's limits and features, with its own exceptions. The service's owner makes and changes plans and exceptions without a release; it holds from the next request on. (F31)
- **R11.** The same limits hold on pages, for agents and for everything in the background. (F31)
- **R12.** Accepted messages and waitlist sign-ups count toward the month's limit; held ones don't. A released one counts then. Deleting gives nothing back. (F31)
- **R13.** What comes over the limit is kept for a month and waits; the owners are told; more room brings it to the inbox with the notices it missed. (F32)
- **R14.** Held messages are kept for the plan's number of days, 14 at first, and can be read up to the allowance for spam. (F31)
- **R15.** At every limit a person sees which one it is, and who can change it. (F32)
- **R16.** A plan decides on emails for new messages, emails to waitlists, and agents. Emails about the account always go out. (F31)
- **R20.** Emails about new messages go to people in the organization, and to any other address only after a yes there: once, by a link. (F13, F29)

**The service**
- **R17.** A webhook or chat address of a hosted form never reaches the service's own network, and an error does not say what is there. (F14)
- **R18.** A self-hosted install works exactly as before and shows nothing of this. (F29, F31)
- **R19.** One command backs up the whole service, and one organization can be put back from it without touching the others. (F20, F29)

## 5. Acceptance criteria
**Accounts**
- **AC1.** `auth.signup` 1 and 2 match the design; an account made there can't be used before its link is opened. (R1, R2)
- **AC2.** The terms' version and the time are stored with the account; without the tick no account is made. (R1)
- **AC3.** `auth.verify` 1 to 4 match the design; the link works once, for 24 hours, and a newer one ends the older. (R2)
- **AC4.** `auth.forgot` and `auth.reset` match the design; the link works once, for 1 hour; a new password signs out every device; an unknown email gets the same answer in the same time. (R3)
- **AC34.** Signing up with an email that has an account gives the same "Check your email"; its owner gets an email that says so. A link by email only acts after a click on the page it opens, and in another browser asks for the password. (R1, R2, R3)
- **AC5.** `auth.signin` hosted matches the design. Capitals in the email make no difference. (R4)
- **AC6.** `settings.account` hosted matches the design, without the delete card; a new email counts after the link sent to it is opened, and the old address is told. When the new address has an account already, the page says the same and the owner of that account is told by email. (R4)
- **AC7.** Too many tries to sign up, sign in, or ask for a link are slowed down, for an address and for an account. (R1, R2, R3, R4)

**Organizations and members**
- **AC8.** `org.create`, `org.switch` and `org.settings` general match the design, for an owner, an admin and a member. (R5, R7)
- **AC9.** For every page, action and agent tool: someone from another organization gets "not found" with a real id, and nothing is changed or told. (R6)
- **AC10.** Two tabs with two organizations each act on their own. (R5, R6)
- **AC11.** `org.members`, `org.invite` and `org.accept` match the design; an invite works once, for 7 days, only for the address it was sent to, and not after it was taken back. (R7)
- **AC12.** For every page, action and agent tool the table of §5a holds, for each role. (R7)
- **AC13.** The last owner can't leave, be removed or become less. (R8)
- **AC14.** Someone who is removed is out at their next click, and so are their agents. (R7, R9)
- **AC15.** `settings.approve` with the choice of an organization matches the design; the agent sees that one only. (R9)

**Plans and limits**
- **AC16.** A plan made or changed by command on a running service holds at the next request, without a restart. (R10)
- **AC17.** An exception for one organization changes only that one; `plan.usage` 1 to 4 match the design and show the numbers in force. (R10, R15)
- **AC18.** Over the number of forms or people, a page and an agent refuse to make another and say why (`limit.reached`); what is there keeps working. (R11, R15)
- **AC19.** The message after the last of the month is thanked as always, is stored, and shows its text nowhere: page, search, export, agent, email, chat. (R12, R13)
- **AC20.** `limit.waiting` 1 to 3 match the design; after more room the waiting ones are in the inbox, oldest first, with their notices sent once. (R13)
- **AC21.** Someone who sends every message to spam can read as many as the plan has messages, and no more, on a page, in an export or through an agent. (R14)
- **AC22.** A wave of spam takes none of the month's messages. (R12)
- **AC23.** After 14 days a held message is gone, after a month a waiting one; on a self-hosted install held ones stay 30 days as today. (R13, R14, R18)
- **AC24.** The owners get one email when four fifths of a limit are used and one at the first waiting message, once for each limit in a month. (R13)
- **AC25.** A plan without emails sends none for messages and to waitlists, says so where they are set up, and still sends account emails; chat and webhook notices go out. (R16)
- **AC36.** An address of nobody in the organization gets one email with a link, and no message before the yes there; `form.notify`, `confirm.link.notify` and `email.new.notify` match the design. The yes holds for every form of that organization and for no other one. (R20)
- **AC26.** A plan without agents refuses every token and connection, and `settings.tokens` says why. (R16)
- **AC27.** Counts are right after the program was killed at any moment, by the next morning. (R12)

**The service**
- **AC35.** Someone who has an organization on the first plan can't make another one on it, by any way. (R12)
- **AC28.** No address of a private, loopback, link-local or metadata network is reached: typed as a number, by a name, by a name that changes its answer, or through a redirect; nor the service's own public address. (R17)
- **AC29.** All tests of phase 1 pass unchanged on a self-hosted build, an install of 1.3.0 upgrades as before, and no page, email, tool or guide of it names an organization or a plan. (R18)
- **AC30.** 3,000 organizations with traffic on 200 at once: no answer is lost, and memory and open files stay under the numbers of the design. (R6)
- **AC31.** A backup made while messages arrive is put back for one organization; the others are as they were. (R19)
- **AC32.** The five emails match the design in light and in dark, and each has a plain text. (R1, R2, R3, R7, R13)
- **AC33.** Every new page meets what phase 1 set: no sideways scroll at 320, 390, 768 and 1280, 4.5 to 1, 44 pixels, by keyboard, without JavaScript. (R1, R5, R7, R15)

## 5a. What each role can do

That a member reads and marks, and does not delete or export: (owner, 2026-12-22). The rest of the table: (default).

| | Owner | Admin | Member |
|---|---|---|---|
| Read messages, held ones and waitlists; mark; "Not spam" | yes | yes | yes |
| Delete, export; forms, waitlists, rules, sending to a waitlist | yes | yes | no |
| Invite and remove people, change roles | yes | yes, not an owner's | no |
| Name of the organization | yes | yes | no |
| The plan | yes | sees it | no |
| Export everything, delete the organization (specs/payments.md, R20 and R21) | yes | no | no |
| Access tokens and connected apps | own ones; can end anyone's | own ones; can end a member's | own ones |

## 6. Decisions
- **D1.** One database for each organization, counts in the main one. (owner, 2026-12-22)
- **D2.** Only accepted messages count; spam has its own allowance as large as the plan's, and is kept 14 days. (owner, 2026-12-22)
- **D3.** A waitlist sign-up counts like an accepted message, because it can carry text too: else it is the next free way around the limit. Over the limit it gets its position and waits as well. (owner, 2026-12-22)
- **D4.** A waiting message is not freed by a new month, only by a bigger plan or an exception. (owner, 2026-12-22)
- **D5.** The plans a new service starts with, and their numbers, are set by command on the server. They are not in this repository. (owner, 2026-12-15)
- **D6.** Without payments, a limit says "Ask us for more" with the service's contact address; phase 3 puts "See plans" there. (default)
- **D7.** The daily quarantine email is not sent on hosted in this phase. (default)
- **D8.** A person can be in many organizations; each has its own plan. (default)
- **D9.** The links to the terms and the privacy policy are settings; the hosted service does not start without them. (default)
- **D10.** An organization starts with the plan marked as the first one, and nobody is asked to pick. (default)
- **D11.** One organization on the first plan for each person. Every further one needs a bigger plan or an exception. (default, shown to the owner)
- **D12.** Signing up never tells that an email has an account, so `auth.signup` 3 is not built; the email tells its owner. (default, shown to the owner)
- **D13.** A link by email opens a page with a button, because programs that check emails open links by themselves. (default)
- **D14.** People are shown by their email; nobody is asked for a name. (default)
- **D15.** Invites that wait count as people. An invite ends when whoever sent it leaves or may no longer invite; the address of someone who left is taken off the forms that notify them. (default)
- **D16.** After a password reset the person's sessions end; their agents' tokens stay, as today, and the page says so. (default)
- **D17.** An organization's name can't hold a web address, because our emails carry it. (default)
- **D18.** States nobody drew are built from the shared parts and shown to the owner in pictures before they are built: not allowed; confirm a link; waiting sign-ups; "Not spam" when the month is full; an invite to a full organization; leaving as owner or admin; the emails for a new address and "you have an account already". (default)
- **D19.** Emails about new messages go at once to people in the organization; any other address confirms it once by a link, or anybody could have our server write to a stranger. (owner, 2026-12-24)

## 7. Open questions
None.
