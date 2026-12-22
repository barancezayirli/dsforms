# F5 · the tests on GitHub are green again

Commits: e71d76a (lighter tests), a1b3ad5 (measuring, taken out in 3139807), 3139807 (orders not drawn), d612036 (first start copied), 7c3a0e8 (two parts). No code of the program changed; `internal/postbox` is test support.

## 1. e2e/order.spec.ts
- Reason: on GitHub the browser draws without a graphics card, and each of 60,596 steps laid the page out and drew it. Splitting alone did not help: in run 51120868272 all six parts hit 30 s.
- Now: the page is `display: none` while the orders are tried, and the test is six, by the first two choices. Each part fails when the page offers a choice there that no part begins with.
- Undrawn, a page has no focus, so Escape is pressed on the page as a whole. A seventh test tries all orders of three steps drawn (680, in 0.7 s here), with Escape in the panel 74 times. A start.js that ignores Escape there passes the six and fails this one.
- Nothing lost: 3,491 states before; 3,491 in the six parts together, the same ones (ids, names and times made equal), and the same undrawn. 7,298 orders before, 13,671 now, since the parts overlap.

## 2. The root package
- Reason: work, not waiting. A memory disk (/dev/shm) made no difference on GitHub. The time went to making a database for each test, to patterns reading HTML over and over, and to four packages sharing 4 cores.
- `installAt`, `firstInstall` and `shippedTemplates` (shared_test.go): one first start, copied; templates read once. `readHTML` (look_test.go) reads without patterns; fuzzed against the old one, 1.5 million inputs, the only difference being a fault of the old one on broken UTF-8.
- `TestAnActionOfTheQuarantineLeadsNowhereElse`: the hand-sent requests run for each state of the message (inbox, gone, held), not six times. `TestNotSpamPressedTwiceSendsOneEmail`: still 20 rounds, on a page with one message.
- A slow runner still took 255 s, so the workflow runs `-run=^Test[A-E]` and `-skip=^Test[A-E]` beside each other. e2e/workflow.spec.ts holds them to one pattern.

## 3. The two that failed once: both faults of the test
- The rule test: the page lists the newest rule first. When a second passed between two inserts, 45.155.204.0/99 stood before 45.155.204 and was taken for it. Reproduced word for word by making the rules in the other order; both orders are tested now.
- The mail test: its email was 39 MB, and making it under -race counts in the 20 s. On GitHub it took 3 to 9 s beside the root tests alone; in the failed run four packages ran. Inferred, not caught in the act: a buffer on the way that swallows the whole email would have looked the same, and that too is a fault of the test, not of the program. GitHub's own buffers should hold 32 + 4 MB at most. The email is 13 MB now, and a postbox with a Step takes little unread (own test).

## 4. The browser tests over 15 s (run 51133776900: 8 in names.spec.ts, 11 in command.spec.ts)
- e2e/names.spec.ts: 8 tests are 24. Ten pages to a test, the token steps in one of their own; one sign-in instead of one for each page; `test.slow()` is gone. Counted before and after, the same ones: 192 looks at a page, 168 questions, at 4 widths and 2 ways of naming.
- e2e/command.spec.ts: still 23 tests, 11 of them "runs every browser test when only ... changed". They run one after another, so no four builds share the cores and the workflow's tool is built once. Only the test of the clean checkout installs; the others get a copy of the installed tools (`installed`, support/harness.ts).
- In Linux with 4 cores, busy computer, old beside new: names 29.3 to 43.7 s, now 3.3 to 5.4; command at most 14.6 s, now 6.2. On GitHub (run 51142891660): names at most 6.6 s, command at most 16.5 (22.3 before) and 15.8 (26.3 before); these tests have a limit of 400 s.

## Times on GitHub (seconds)
| | before | after |
|---|---|---|
| root package | 226, and over 300 in four runs | 173 and 255 whole; in two parts 122 and 74, then 174 and 78, then 182 and 80 |
| order.spec.ts | over 30 | 3.4 to 11.0 a part |
| all browser tests | 2.6 to 3.1 min, red | 2.8 to 5.9 min, green (5.9 with T13's tests in it) |

## Left
- Run 51142891660 (4.9 min of browser tests, 505 passed; root 121 and 101 s) was red for T17's `TestAPostMeansTheSameHoweverItIsSent` alone. Go 1.25.4, GitHub's and go.mod's, writes a line break in a field's name as it is; 1.27.4, on this computer, as %0D%0A. The test's sender now writes it so in both.
- `TestARestoreKilledAfterAnyStep` (F6's) failed in 3 of the first 5 runs here and passed in runs 51128635846, 51129658252 and 51133776900, which are green, three in a row: "the file is whole without its journal" (killed_test.go:98).
- Run 51133776900, the slowest: Go parts 5m02 and 2m29, browser job 12m27, of which 6m08 installing the tools and Chromium.
- Merged with feature/phase-1 (19dcf6c with T13 and T14, then d388d8b with T17). `newInstall` is T17's now, and ours is `firstInstall`. The copied data file is `routes.db`, a name T13's test of the backups reads on the page.
