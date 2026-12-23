# QA round, phase 1, part B

Commit 8efc910bbefa7c3d05ecd2f37295a6a05790e81a (feature/phase-1). The computer was busy with another check run.

## How it was started
`go build -o app .` in a detached worktree. Then three copies, each on empty data, with `SECRET_KEY` as in AGENTS.md:
- 18320: email to a local sink on 18330 (made for this round), MCP and OAuth on, rate limit raised. Filled through its pages and posts.
- 18321: defaults (no email, MCP off, rate 5 burst, 6 a minute). Empty, first-day, slowed-down and fault states.
- 18322: as 18320. The written list of actions with JavaScript off.

Faults and ages were made in the data file, as `e2e/` does (a table renamed away, `held_at` and `created_at` moved back, one rule that can't match).
Pictures and pages were compared by eye at 1280 and 390. Contrast: axe `color-contrast` plus measured field borders, icons and placeholders.
Not done here: the start on a copy of the last release's database (AGENTS.md step 1).

## Criteria

| ID | What I did | What I saw | Verdict |
|---|---|---|---|
| AC16 | Signed in with a 43 character user name; states 1-5, 8-11 (10 and 11 with a table renamed away) | Menu, rail at 800, phone menu, warnings and notices as drawn; long name cut with dots in the menu | pass |
| AC17 | Sign in, wrong password, 5 wrong tries, sign out with the sessions table away, sign in from an app's request | Each message as written; the app's request came back after sign in | pass |
| AC18 | Overview: no form, form and nothing, all read, filled, 7 and 90 days, 40 forms, table away, one address posting 10 times | Dashes, never 0, when unread; "throttled" for the fast sender | pass |
| AC19 | Forms list with none, 1, 4, 40, a long name, no notify address | As the brief | pass |
| AC20 | States 1-6, 8, 9, 12 on 70 messages | As drawn (column head "Signals"; tags are a later phase). State 11, the held count alone unreadable, could not be made: it shares its table and index with the list | blocked (state 11 only) |
| AC21 | Plain, 600 words, fields only, 24 fields, own page, first and last, passed, restored, reasons unreadable, hidden text, delete question; right-to-left too | As the brief; no Reply without an address, and it says so | pass |
| AC22 | Nothing typed, results, none, typing at 390 | As the brief | pass |
| AC23 | States 1-9, 11-14 with 36 held | As drawn; after "Not spam" the message is in the inbox and the sink got the notification | pass |
| AC24 | Filled, empty, added, wrong value, a rule that can't match, allow note, strictness | As drawn | pass |
| AC25 | An unknown address; a page with a table away | Both pages have the look | pass |
| AC26 | New form, errors, settings, snippet, test button, delete question; fields compared with 1.3.0 | Every field and button is there | pass |
| AC27 | All named waitlist states, with a refused address | As drawn, except `waitlist.sent`: once nothing waits, the app shows no progress bar; the pictures "done" and "some failed" show one (tried both). "This week" on people is not drawn (T13 notes) | **fail** |
| AC28 | All named settings states; restore of a bad file, a good copy, and with the database held | Match. "Restore failed and put back" could not be made (a held database gives "could not be started") | blocked (that state only) |
| AC29 | Plain post, then the thank-you page | "Thanks, that came through", no Formward line | pass |
| AC30 | 30 signed-in addresses and 8 public ones, device light and dark | All follow the device | pass |
| AC31 | The same at 320, 390, 768, 1280 | None scrolls sideways | pass |
| AC32 | The signed-in pages at 390, every link, button and field measured | All 44 by 44 or more where hit (the search field's label is 362 by 44) | pass |
| AC33 | As above, light and dark | No text, field border or icon below the limit | pass |
| AC34 | Tab and Enter only: sign in, open, Reply (a mailto link), delete and confirm | Done; focus visible at every stop | pass |
| AC35 | The 40 actions of `e2e/support/actions.ts`, run by my own script against 18322, JavaScript off; end screens looked at | All 40 done (B/AC35-nojs.json) | pass |
| AC43 | Opened held messages with many fields | Every field, then the message | pass |
| AC44 | A held message with a forged chat turn | Pointed out with the same box as an accepted one | pass |
| AC45 | At 390 and 320 tapped held messages, also far down and on page 2 | The panel's top lands 12 px from the top | pass |
| AC46 | Opened a message on page 2, "Not spam" | That one left the quarantine and is in the inbox | pass |
| AC48 | The same with Tab and Enter only | Done, focus visible | pass |
| AC49 | Each save, send and delete, with and without JavaScript | Creating a form and deleting a form say nothing on the next page (waitlists say "created" and "deleted"). After sending an email to a waitlist the page shows the state "sending" and counts, no notice | **fail** |

## Extra findings
- At 390, after deleting or releasing the open held message the next one opens, so the screen is not the list.
- A cross-origin `fetch` to `/f/` with `Accept: application/json` gets no `Access-Control-Allow-Origin`, so a page can't read the answer. 1.3.0 is the same.

## E2E
Run by the lead.
