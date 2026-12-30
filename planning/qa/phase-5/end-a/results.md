# Phase 5, QA round, part A (tags and agents), commit ee377bfe

Built with go1.25.14. Install on empty data, a copy of a 1.3.0 database, and the hosted service on its own folder; MCP spoken over HTTP; a mail sink and a receiver of our own. The computer was busy.

| Criterion | What was done | What was seen | Verdict |
|---|---|---|---|
| AC3 | A member tagged; CSV, "Export everything", install backup and restore, hosted `backup create` and `org restore` | Tags in each; restores bring them back (ac3-rows.txt) | PASS |
| AC5 | An action for a tag; tags added by person and agent, again, at once, to older and held messages | Once for each new message, never for an older one (ac5-runs.txt) | PASS |
| AC7 | 50 of 60 messages tagged in one call, the rest listed as untagged | As asked (ac7-calls.txt) | PASS |
| AC8 | An agent made a form with fields, actions, texts and a freebie; a person turned the link on; messages sent | With `only_these_fields: true` all of it happens. Without it (the default) `required` and the kind Email do nothing: a message without the required fields is taken, the freebie is not emailed and the waitlist leaves the person out for "Work email" (ac8-rows.txt) | FAIL |
| AC10 | Well over 15 orders of calls toward a new address, chat, webhook, page and link | Nothing reached a new place without a click (ac10-rows.txt) | PASS |
| AC11 | Every change that could lose a message, on forms with messages | Each refused with the page (ac11-responses.txt) | PASS |
| AC18 | Old tokens and apps, the whole way after the update and on hosted | Neither new permission; old form as before; whole way works (ac18-rows.txt) | PASS |

## Again, after the mend (commit 0b93c7cc)

| Criterion | What was done | What was seen | Verdict |
|---|---|---|---|
| AC8 | An agent made a form with fields alone, a waitlist, a webhook and a freebie, on an install and on hosted; a person turned on what waited; a visitor used the ready-made form and the code under Connect | All fields there; a send without a required one refused with words; a whole one arrives, with the freebie by email and the person on the waitlist (ac8-again.txt, ac8-again-refused.png) | PASS |
