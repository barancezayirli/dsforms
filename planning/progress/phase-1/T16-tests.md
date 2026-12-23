# T16 · tests stage
No stub. Every red is on the program as it is; each green case went red on a broken line in a throwaway copy. Pictures: planning/qa/phase-1/T16/before/.

| Item | Test | Now |
|---|---|---|
| R11, AC31, AC32, AC33, D1, R12 | e2e/every-page.spec.ts, one visit for each page and state of `everything` (support/pages.ts): four widths, both looks, axe, own pixels, a finger, Tab | 7 of 111 red: 1, 2, 3 |
| AC32 | the same file, "in a busy app, on a phone": 15 lists, each entry from top to bottom | green |
| R11 | "a message opened over its list fits…" at 390, at its top and at its end | green |
| AC31 | "at 320 a long address to copy scrolls in its own box" | green |
| AC31 | "sign in" and "consent": the name beside the mark at 11 widths | red: 4 |
| AC35, R13 | e2e/no-script.spec.ts: 40 actions of support/actions.ts, with a script and without | 1 red: 5 |
| AC35 | the list against every `.Post(` of the program, and against each `data-` hook of static/*.js | green |
| R11 | e2e/pages.spec.ts: each template is on the list, and each of its words and field errors is seen in a state | green |
| AC33 | e2e/helpers.spec.ts, `tooPale` (support/drawn.ts) on pages made by hand | green |
| T16-AC1 | moved_test.go | green |

## For the builder (built since)
1. The search field's edge, 1.17 and 1.74 to 1. 2. The ring of a name in the inbox at 390, through the date. 3. "Change it now" under the head beside a long form name.
4. No "Formward" on the pages without a menu from 641 to 860. 5. "Copy" without a script.

## Second round, after the build and its review (W1 to W7)
Asked of every page and state in every-page.spec.ts, and of all 15 lists at 390 and 320. All red but the last two:
- W1 `expectFitForAFinger`: a circle of 44 px that a press hits (elementFromPoint). Names in the inbox 33 to 35 high, in the quarantine 37, "Create a form" 33.
- W2 `byKeyboard` (support/keyboard.ts): no ring through words: a long name and its date, "review them" and the number over it, "Create a form", and "Remove" of the
  signups and the date at a main column of 448.
- W3 the same walk, back with Shift+Tab: nothing with the focus, its ring too, is under the head: 1 to 3 px in Chromium. And in the panel "New token" the choices go under
  its bar at 390.
- W4, W5 `brokenWords`: "just now", "12m" and "1h" in the quarantine; an address beside its label that would fit on a line of its own (messages, a held one, a new token).
- W6 `headApart`: "Settings" and "Write to everyone" stand alone at a main column of 448 and 560. W7: look.spec.ts, no page names a key without the script.
- Green, red on four breaks: at a main column of 700 px and wider the head is one row that stays, below that it scrolls away.
- What tests share is filled before the first of them and read-only: a message opened there stays new, and a test that changes anything in it fails (support/test.ts).
- Third round, W10: "a list beside the menu", the 15 lists at 641, 700, 800, 861 and 960 with both menus: heads on their columns, a name of 120 px whole. Red: the inbox and the
  quarantine, which are also asked at a main column of 640 (stacked, with a phone's rules for a row) and 641 (a table), and in a window of 640 (stacked).

## For who adds a page, a state or an action
- A page: `pages` (its route), with its template in `templates`. A state: `states`, with `data` for the app it needs: `full` is a busy app (support/full.ts), read only.
- An action: support/actions.ts, one `run` that fails unless it is done; a new hook of a script goes into `hooks`, with how it is done without.
- Two lines no state can show are in `unseen` (pages.spec.ts), each with why. Left out of AC33: the bars and lines of the charts, whose numbers stand beside them.
