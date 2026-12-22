# T7 · tests stage

Commit: the one with `Tests: T7`. Stub: `firstDay` in internal/store/aggregates.go (a wrong value), since "just after midnight" needs a clock.
Every new test went green on a rough build in a throwaway copy, and each that is green today went red on a broken line there.

| Item | Test | Now |
|---|---|---|
| R16 | internal/store/days_test.go: when a period begins; four queries count the chart's days, in three time zones | red |
| R16 | internal/handler/gridlines_test.go: a line of the chart stands at its number | red |
| R16, AC18, AC40, D22, E9 | overview_test.go: each number and the chart for 7, 30, 90 and odd periods; a known 0; three steps; one chart; each query refused in turn | red |
| AC18 | overview_test.go: a message as typed; someone too fast; the same queries for 1 and 200 forms | green |
| AC19, D22 | forms_test.go: each query refused in turn red; each card its own, names as typed green | |
| AC26, R13 | forms_test.go: mistakes, saved unchanged, "Saved.", not saved, gone, database fails, chat address without a script, a name of white space red; the example code used for real green | |
| AC26, R13 | chat_address_test.go: a failed try never shows the chat address, on the page, in a cookie, in the log | red |
| AC18, 19, 26 | look_test.go: the four pages are off the list; the old chart colours | red |
| AC18, 19, 26, R13 | e2e/forms.spec.ts, 19 tests: 11 red, 8 green; question.spec.ts: deleting a form, 4 green | |

## For the builder

- data_failure_test.go refuses the nth query of a page, whichever it is. A page may show the true figure or "—", with the warning, and never "No forms yet" or "0 forms". The cards must still be listed when their counts can't be read, so the list needs a query that does not count.
- Read from the page: the words and their order as in picture home-light (label, number, change, note); a card as "total 60 unread 13 held 15" or "60 total 13 unread 15 held"; the chart as `<rect>`s, held at the foot; the period by `name="range"` or `?range=`, with `checked`, `aria-current` or `aria-pressed`.
- The dash means "can't be read", so "Held" by form shows 0 for none. The change against an empty period stays "—" (picture).
- Steps: "Create a form", "on your site", "Send a test". Today's words stay on the page too.
- A mistake is said once, at its field: `aria-invalid`, `aria-describedby`. Not saved: "Your changes were not saved. Try again."
- `test-webhook`: an `Accept` with text/html gets a page ("Delivered.", "Failed: …"), a script gets JSON as today.
- chat_address_test.go: `webhook.Sender.Send` gives a reason without the address, its host, path or token, also when the answer repeats it; the log of a real message has the same words. internal/webhook/moved_test.go: 307 and 308 are followed; 301, 302 and 303 are not, and `Send` says "the address has moved; put the new one here", not where to.
- `UpdateForm` says nothing when the form is gone; it has to. A strictness of 7 is lost today when saved.
- `Spark` of `kpi`, `SparkViewBox` and `sparkHeight` are free to go: no test names them.
- Days are UTC, as today; the greeting and "3h" use the server's clock. Queries today: Overview 7, forms 5, and 2 for the sign-in.
- `HeldSince` and `TopSpamSignals` are also read by the quarantine page and `get_stats` (MCP): they change with it.

## For the ui-checker (pictures home-*.png, hosted-forms-light.png without what is hosted; light and dark, 1280 and 390)

Start the program on an empty folder. `fillAmounts` (overview_test.go) lists good amounts; a row is `INSERT INTO submissions (id, form_id, data, created_at, is_held) VALUES (…, datetime('now','-3 days'), 0)`.
- home.overview.1: 26 unread, 8 held; .2: `UPDATE submissions SET read = 1`, none held; .3: a new install; .4: a form, no message; .5: `?range=7`, `?range=90`; .6: 40 forms, thousands of rows.
- .7: `ALTER TABLE waitlist_entries RENAME TO gone` (the numbers of the menu), or `ALTER TABLE submissions RENAME COLUMN read TO gone`; rename back after. .8: post to `/f/x` more often than RATE_BURST.
- forms.list.1 to 5: 4, 0, 1 and 40 forms; a name of 200 letters without an address. Also: does each small chart fit its card, and does the tile "New form" line up.
- forms.edit: new, a mistake in each field, settings, saved, not saved (`CREATE TRIGGER t BEFORE UPDATE ON forms BEGIN SELECT RAISE(ABORT,'x'); END`), the question before deleting, a chat address that answers 500. The strictness as one shape; type, spacing, focus rings.
