# T7 · tests stage

Commits: the ones with `Tests: T7`. Stubs: `firstDay` (built), and `webhook.Sender.Try` (review), which has to say that the address sent us on.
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
| Review | 1-23, built: settings_test.go, internal/handler/percent_test.go, internal/store/form_order_test.go, look_test.go, e2e. 24-36: paste_test.go (27, 30, 25, 34, 36), settings_test.go (29), overview_test.go (31), chat_address_test.go (28, green), look_test.go (34), e2e/forms.spec.ts (24, 26, 27), e2e/parts.spec.ts (32, 33, 35) | red |

## For the builder

- data_failure_test.go refuses the nth query of a page, whichever it is. A page may show the true figure or "—", with the warning, and never "No forms yet" or "0 forms". The cards must still be listed when their counts can't be read, so the list needs a query that does not count.
- Read from the page: the words and their order as in picture home-light (label, number, change, note); a card as "total 60 unread 13 held 15" or "60 total 13 unread 15 held"; the chart as `<rect>`s, held at the foot; the period by `name="range"` or `?range=`, with `checked`, `aria-current` or `aria-pressed`.
- The dash means "can't be read", so "Held" by form shows 0 for none. The change against an empty period stays "—" (picture).
- Steps: "Create a form", "on your site", "Send a test", each with a short line on how, and nothing else on the first day.
- A mistake is said once, at its field: `aria-invalid`, `aria-describedby`. Not saved: "Your changes were not saved. Try again."
- `test-webhook`: an `Accept` with text/html gets a page ("Delivered.", "Failed: …"), a script gets JSON as today.
- chat_address_test.go, internal/webhook/moved_test.go: a reason never has the address, its host, path or token, nor where it leads. Slack and Discord follow 307 and 308; plain JSON 302 and 303 too, and then `Try` says so. No Referer goes on.
- `UpdateForm` says nothing when the form is gone; it has to. A strictness of 7 is lost today when saved.
- `HeldSince` and `TopSpamSignals` are also read by the quarantine page and `get_stats` (MCP): they change with it. Days are UTC; the greeting and "3h" use the server's clock.
- Review: `UpdateForm` first, then read the saved form for the heading and the code. `At(field)` stays, the stand-in templates of admin_test.go use it. `data-confirm` has the question's text, the title is an attribute of the same form. The number counts held ones too; one is "Its 1 submission goes with it, …". Where the box can't be shown the browser's own box says title and text.
- Review 24-35: in a template `| html` counts as the page's own escaping, so the code to paste needs an escaping function of its own. The first day needs the number of waitlists, not of signups. "The code can't be shown right now." stands where the code was, without its button. The consent page is not on `.bare` yet, and its buttons are 42 px high all the same. A rule in app.css can't start with `.col-side` outside of Pages (look_test.go).

## For the ui-checker (pictures home-*.png, hosted-forms-light.png without what is hosted; light and dark, 1280 and 390)

Start the program on an empty folder. `fillAmounts` (overview_test.go) lists good amounts; a row is `INSERT INTO submissions (id, form_id, data, created_at, is_held) VALUES (…, datetime('now','-3 days'), 0)`.
- home.overview.1: 26 unread, 8 held; .2: `UPDATE submissions SET read = 1`, none held; .3: a new install; .4: a form, no message; .5: `?range=7`, `?range=90`; .6: 40 forms, thousands of rows.
- .7: `ALTER TABLE waitlist_entries RENAME TO gone` (the numbers of the menu), or `ALTER TABLE submissions RENAME COLUMN read TO gone`; rename back after. .8: post to `/f/x` more often than RATE_BURST.
- forms.list.1 to 5: 4, 0, 1 and 40 forms; a name of 200 letters without an address. Also: does each small chart fit its card, and does the tile "New form" line up.
- forms.edit: new, a mistake in each field, settings, saved, not saved (`CREATE TRIGGER t BEFORE UPDATE ON forms BEGIN SELECT RAISE(ABORT,'x'); END`), the question before deleting, a chat address that answers 500. The strictness as one shape; type, spacing, focus rings.
- Review, sizes: the copy button at 390 (14), 20 px in the delete card (15), small gaps in "By form" at 390 (20), nothing wraps under a number at 768 (21), buttons 33 px in cards and 38 px in the header, 44 px at 390 (23), the circled mark (18).
