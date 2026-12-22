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

R13, the menu without a script: e2e/look.spec.ts has it already (green).

## For the builder
1. AC33: the edge of the search field in the header is 1.17 to 1 in light and 1.74 in dark; 3 is needed. `--field` instead of `--edge`; on paper it is 2.87 in light, so
   the box needs the sheet inside and a slightly darker edge. "the frame" and "the menu, narrow".
2. AC33, focused row: at 390 the ring of a name in the inbox runs through the address and the date (`.list-inbox a.person-name` in static/inbox.css is made bigger for a
   finger by padding, and the ring goes around that). Keep the 44 px, and draw the ring around the words. "form, the focus in a row".
3. R12, keyboard: with a form name of 200 letters the header is two rows high and covers "Change it now" when it gets the focus at 1280 (`scroll-padding-top: 82px`).
   Five states of "form, …".
4. AC31: from 641 to 860 wide the pages without a menu lose the word Formward: `body:not(.rail-manual)` sets `--side-text: none`, meant for the menu.
5. AC35: without a script "Copy" and "Copy snippet" are there and do nothing. Hidden without it, as `data-js` does; the address can be selected.

## Second round, after the build
- Red, AC32: no word is broken inside on a phone where it would fit (`brokenWords`, asked of every page and state at 390 and 320). Two: "just now" beside a long form name
  in the quarantine (`.list-held .cell-form`), and "Authorization:" at 320 beside "Send it as", once a token is made.
- Green, each red on four breaks: the head at a main column of 699, 700, 860 and 1028 px, with both menus: one row that stays, or it scrolls away; never over the focus.
- What tests share is read-only: a message opened there stays new (a trigger in the app's data), and a test that changes anything in it fails (support/test.ts).

## For who adds a page, a state or an action
- A page: `pages` (its route), with its template in `templates`. A state: `states`, with `data` for the app it needs: `full` is a busy app (support/full.ts), read only.
- An action: support/actions.ts, one `run` that fails unless it is done; a new hook of a script goes into `hooks`, with how it is done without.
- Two lines no state can show are in `unseen` (pages.spec.ts), each with why. Left out of AC33: the bars and lines of the charts, whose numbers stand beside them.
