# QA round, phase 2, part A

- **Commit:** c411be17, built with Go 1.25.4.
- **Start:** the hosted mode (`HOSTED_DIR`) on an empty folder, `LISTEN_ADDR=127.0.0.1:18900`, plain http, so with `MCP_ALLOW_INSECURE=true`;
  `MCP_ENABLED` and `MCP_OAUTH` on; a mail catcher of its own on 18901/18902. The plans and their numbers here are made up.
  The program was restarted between steps to empty its counts of tries.
- **Driven with:** Chromium through Playwright, one saved session for each person; agents through real calls to `/mcp`.
- **Expiry (24 hours, 1 hour, 7 days):** not waited for. The end stored for that one link or invite was moved back in the database, one minute before and one after.
- **Data:** forms, waitlists, rules, invites and messages were made through the pages and public addresses.
- Evidence is in `A/`.
- **Result:** 17 pass, 1 fail, 0 blocked.

| ID | What I did | What I saw | Verdict |
|---|---|---|---|
| AC1 | Signed up with bad input, without the tick, then properly; signed in before opening the link | Both pages as drawn; before the link, sign-in is refused and `/admin` leads to sign-in (`ac1-*`) | pass |
| AC2 | Sent the form without the tick; read the stored rows | No account and no email without it; version and time stored for each account (`ac2-terms.txt`) | pass |
| AC3 | All four pages; "Send it again"; older, newer, used and expired links | The older link ends when a newer one is sent; works once; works one minute before 24 hours, not one minute after (`ac3-*`). Cosmetic: see extra 3 | pass |
| AC4 | Forgot and reset with two signed-in devices; known and unknown emails, timed | Older link dead, newest works once and within 1 hour; both devices signed out; same page and about 1 ms for known and unknown (`ac4-*`) | pass |
| AC34 | Signed up with another person's email in capitals; opened links by GET only and in another browser | Same "Check your email"; the owner is told; the second password does not work; a GET acts on nothing; another browser is asked for the password; an invite for an existing account asks to sign in first, then offers Join (`ac34-*`, `ac11-accept-after-signin`) | pass |
| AC5 | Signed in with capitals; wrong password | Capitals make no difference; hosted sign-in has Email, "Forgot your password?" and "Create an account" (`ac5-*`) | pass |
| AC6 | Changed an email: wrong password, link unopened, opened in another and the same browser, used again; then to an address that has an account | Old email signs in until the link is used, new one after; old address told then; taken address gets the same page and its owner an email; no delete card (`ac6-*`). The card asks for the current password, which the picture does not draw | pass |
| AC7 | Wrong passwords, sign-ups and link requests, by place and by account | Slowed after 5 wrong from a place, 20 for an account; 20 emails from a place, 3 for an address (`ac7-tries.txt`) | pass |
| AC8 | Create, switch and settings as owner, admin, member; a name with a web address; empty name | As drawn, without the parts of later phases (`ac8-*`) | pass |
| AC9 | Took pages and forms by crawling the running program; replayed them as the owner of another organization, under the first one's address and under his own with its ids; all agent tools | Nothing changed in the other organization and nothing told. Under its address: all "not found" but one (leave). Under his own: several actions answer as if done, see below; all agent answers equal those for an unknown id (`ac9-routes.txt`) | **fail** |
| AC10 | Two tabs of one browser on two organizations; added a rule in the first after opening the second | The rule went to the first only; each tab lists its own forms (`ac10-*`) | pass |
| AC11 | Members, invite (errors, sent, at the limit), accept (new, signed in, another account, old), send again, take back, 7 days | Once, within 7 days, only for its address, not after taken back (also from a page already open) or sent again (`ac11-*`). An owner is offered the role Owner too; the picture draws Admin and Member | pass |
| AC12 | Every crawled page and form as member; actions against the table as admin; agent tools of each role | Member: 403 on pages of owners and admins, forms refused, mark and "Not spam" work, no delete or rule tools. Admin: cannot touch an owner, their role or their token; can rename, make and delete forms, export, end a member's token (`ac12-*`) | pass |
| AC13 | Only owner tried leave, lower role, remove self; then two owners acting at once, twice | Refused with a sentence; always one owner left (`ac13-*`) | pass |
| AC14 | Removed a member who had a page open, a token and a connected app; removed a person of two organizations from one | Next click "Page not found"; token 401, app 401, refresh refused; the other organization's access stays (`ac14-*`) | pass |
| AC15 | Connected an app as a person of two organizations, picking the second | The picker as drawn, its forms follow the choice; the app sees that organization only (`ac15-*`) | pass |
| AC35 | Five creations at once; post to both addresses; after handing the organization on and leaving | One organization of five; refused every other way (`ac35-*`). No agent tool creates one. A member of others only may make one | pass |
| AC36 | A form to an address outside; opened the link twice, said yes; messages to two forms here and one elsewhere | One email per organization with a link; no message before the yes; after it, both forms here, none from the other organization; a member's address needs no yes (`ac36-*`) | pass |

## AC9: what failed

Expected "not found". As the owner of Boxworks, with a real id of Acme:

1. Under `/o/<Boxworks>/admin/members/<Acme member>/remove`: "The member was removed." Nobody is.
2. `.../members/invites/<Acme invite>/back`: "The invite was taken back." It is not.
3. `.../quarantine/<Acme held>/restore` and `delete`: redirect with "That submission is no longer held."; `picked`, `empty` and a rule made from it: redirect.
4. `POST /o/<Acme>/admin/organization/leave`: 303 to the caller's own organization, not "not found".

Each answers the same for an id that never was, so nothing is told. Role, "send again", tokens, forms and waitlists do answer 404.

## Extra findings

1. An outside address that said yes gets, under each message, "You get this because you asked for an email for each new message" and "Change it:" with a link to the form's settings.
   That person cannot open it, and neither the email nor any page offers them a way to stop the emails.
2. After the two actions of AC9 (1) and (2), an owner is told of a success that did not happen.
3. Cosmetic: the cards with an icon (verify, "Password saved", "Check your email", accept) have about twice the space above the icon that the pictures draw.
4. A wrong password at sign-in empties the email field too.

## E2E

Run by the lead.
