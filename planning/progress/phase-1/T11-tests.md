# T11 · tests stage

Commits: those with `Tests: T11`. No stubs. The third adds the decisions on the review and the screen check (U1 to U18, A1 to A14). All of it was green on a rough build in a throwaway copy, and each fault put in there on purpose was seen.

| Item | Test |
|---|---|
| R18, D2, AC43, AC44, A13 | quarantine_page_test.go: what a held message says; each threshold where it is meant |
| AC23 | quarantine_list_test.go: numbers, each query refused, headings, size, rows |
| D18, A11, A4 | quarantine_release_test.go; internal/handler/quarantine_notify_test.go: one after another |
| R20, AC46, D8, U5, U11, A3 | quarantine_actions_test.go: each button as it stands on the page; the next message is open; the sender's rule |
| A1, A5 | quarantine_picked_test.go: nothing ticked, some done and some not, 1,100 of which 500 or 1,000 went |
| A2 | quarantine_empty_test.go: what was shown goes, and nothing else |
| AC24, U4, U14 | rules_page_test.go: a whole sentence, tied to its field |
| A3 | internal/screen/sender_rule_test.go and internal/addr/fuzz_test.go |
| U1, A6 | every_address_test.go: every piece, and every address that takes a form, found by the test |
| T5, A7, A9 | look_test.go: the parts `reasons` and `field-tick` |
| U1, U2, U4 | e2e/after.spec.ts: after Back, a reload and an action |
| A10, U10, U15 to U18 | e2e/lists.spec.ts |
| R19, AC45, AC48, U3, U5 to U8 | e2e/quarantine.spec.ts; A12 is in messages.spec.ts |
| E4, E5 | e2e/quarantine.spec.ts ("Back" on a phone); internal/screen/sender_rule_test.go |
| L1, L3, B2, B3, M1 | rules_page_test.go; internal/screen/rules_health_test.go; e2e/quarantine.spec.ts; internal/screen/sender_rule_test.go beside 1.3.0's matcher (matcher_1_3_0_test.go, never changed); every_address_test.go |
| AC23, D8, U2 | e2e/question.spec.ts; look.spec.ts with today.ts, which has the list and the open message apart |

## What the tests take for given

- `#held-panel` holds the open message, and is what has the focus and the name "Held message from X"; its sender is `.person-name`, in rows too; the row's link has `aria-current="true"` while its message is open.
- Links to a message: `sel`, `from`, `size`; to a page: `page`, `size`. `X-Fragment` asks for a piece.
- "Empty quarantine" may name its fields as it likes, but one has the number shown. "128 submissions deleted. 2 that arrived meanwhile are still held."; refused, the notice has the number held now. Without the fields: a 400 page, or a notice of what went wrong.
- "Delete 3 held submissions? This cannot be undone.", "Delete 1 submission? …" in an inbox.
- After "Not spam" and "Delete" of the open message the focus is on the next row, on a phone on its panel; after every other action on the notice.

## For the builder

- A10: Chromium 161 passes a disabled first button over, so Enter still sends. `<button type="submit" formmethod="dialog" hidden>` as the first of the form sends nothing, with and without a script; question_test.go allows just that. A question on the form itself would still be asked: put it on the button.
- A9: the buttons of the bar stay on their page, beside their form, or question_test.go can't read them. The names of the parts are a pick: change them in look_test.go with a `Test change:` line.
- U4 and U5 both want `autofocus`, and the first in the page gets it: the notice steps back when a next message has it.
- The inbox's form that shows nothing must still take no room (messages.spec.ts).
- app.css on `#held-panel`: the margin has to clear the fixed head, also when the panel begins only just under it.
- E4: after "Not spam" the page is loaded anew, and the step before it is the message that has gone. The browser also puts its own scroll back after `popstate`: `history.scrollRestoration = 'manual'` on the list's step keeps the row in sight.
- L2: `DeleteAllHeld` has no test left; it goes with its mentions in internal/store/quarantine.go and AGENTS.md. `ClearHeld` proves the same. L4 stays with the eye.
