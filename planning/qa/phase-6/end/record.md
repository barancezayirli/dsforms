# Phase 6, QA round

Of the pictures only some are kept here. What was mended afterwards is in the report of the phase.

Commit `0e07d944`. 2026-12-31. The computer was busy (load about 7 to 17), so no timing here is a clean measure.

**How it was started.** The hosted program built as the browser tests build it (made-up Stripe of `e2e/support/stripe`,
a clock that can be set, `GOTOOLCHAIN=go1.27.5`), with a mail catcher and a recorder in OpenPanel's place, on an empty
folder. A second build with newer terms for AC5. Self-hosted: a plain build on empty data, and on a copy of the data file
that 1.3.0 made (`testdata/upgrade/v1.3.0.db`); 1.3.0 built from its tag for the way back. For AC8 only, a build whose
report address points at this computer. No outside service was used. All names are made up.

**E2E suite:** AGENTS.md, QA round, names no E2E command. None was run here (the full gate runs it).

**Sum: 16 passed, 0 failed, 0 blocked.** AC12 and AC16 have a reservation in their row.

| Criterion | Result | What was done and seen | Evidence |
|---|---|---|---|
| AC1 | passed | Home, prices, self-hosting at 1440, 768, 390, light and dark: match batch-6 (the header also has "Sign in"), real app pictures, no sideways scroll, no broken picture, headings without a script | `ac1/` |
| AC2 | passed | Price changed at Stripe: shown without a restart. Stripe away and restarted: last prices stay. Paid plans archived: only $0. A service that never read Stripe: "Our plans come soon", no price | `ac2/` |
| AC3 | passed | Four pages match batch-6 at 1440 and 390; linked from website, sign-up, invite, account page; `TestEverySentenceNamesWhatHoldsIt` and the rest of `internal/legal` pass; cookies seen match the privacy page | `ac3/` |
| AC4 | passed | Person to company with another address, restarted: terms, privacy, data page and the terms email have the new one (acceptable use names nobody). Each of eleven settings left out: exit 1, names it | `ac4/` |
| AC5 | passed | Newer terms: email to everybody 40 days ahead; from the day, asked once, for one who signed up and one who was invited; export and account deletion open; forms and tokens go on. Wording slip for somebody who has nothing to export | `ac5/` |
| AC6 | passed | Visit, sign-up the same day, first form and message on two later days, paid plan: one number throughout. A restart between visit and sign-up parts them. DNT, Sec-GPC, a crawler and "Don't count my visits": not counted. Recorder that never answers: pages and sign-up not held up. Real OpenPanel: `planning/qa/phase-6/t71/openpanel.md`, read, not run again | `ac6/` |
| AC7 | passed | All 51 events of the round: no name, address, message word, query, id or whole internet address | `ac7/audit.txt` |
| AC8 | passed | Off and on match batch-4; the block shown equals the bytes received; off again: nothing more goes. The real build tries `formward.invalid` and says it couldn't be sent | `ac8/` |
| AC9 | passed | Approve page matches batch-10; customer owner and member 404; customer token and app 404 at `/service/mcp`; owner's token refused at `/mcp`. Signed out, the approve and deletion pages ask to sign in | `ac9/` |
| AC10 | passed | By protocol: status, misuse, search, plan answered; nothing of a message in any answer. A real agent: `planning/qa/phase-6/t71/agents`, read, not run again | `ac10/answers.txt` |
| AC11 | passed | Suspended and restored by the agent: pages and emails match; forms and lists closed, token and app refused, a waitlist email stopped at 6 of 8 and finished after (each once), export and leave link work, two month bills void, none for the open one. Stripe's test mode: `t71/suspension.md`, read | `ac11/` |
| AC12 | passed | States seen: organization, account, paid, suspended, only owner, errors, locked, kept, done, account done, gone, reason changed, old, closed after yes and after no. Asking, refusals, a stranger's name with an order in it and a post from elsewhere deleted nothing. Not seen: the page for the account that runs the service (the tool refuses to prepare it) | `ac12/` |
| AC13 | passed | Every tool call has a line with its end, also refused ones; only ids in "about"; no name, address or message; the database refuses a change or removal | `ac13/` |
| AC14 | passed | By hand at the made-up Stripe: a bigger plan, a smaller one, an extra, each without a charge. Next night one email with those three and no other; two more nights: nothing more. The spec does not name "the three known differences", so these three were chosen | `ac14/record.txt` |
| AC15 | passed | Updated data of 1.3.0: every new address 404, no page names a plan or the like, nothing sent by itself, old token works, two new settings (usage data off, postal address may stay empty), 1.3.0 opens the data again, its backup goes back in. Container image and Docker steps not run (`t71/update-from-1.3.0.md`, read) | `ac15/` |
| AC16 | passed | First write asks for the address as in batch-10; refused without it; it stands in every email to the list and in confirmations afterwards. **A confirmation of a sign-up does go out before any address is kept** (meant so: `confirm_foot_test.go:64`), and the criterion says so now | `ac16/` |

The whole way as a stranger (website, prices, terms, sign-up, form, messages from another origin, plan, waitlist, address,
cancel, delete organization and account): `walk/`.
