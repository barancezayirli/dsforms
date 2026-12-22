# T9 build: a form's inbox, a message, and search

Commits: 27831a1 (code), 40ffb01 (pictures), and the note after them. No test changed.

## State
- After the fix round (3415ebb, c5ff5e4): `go test ./...` exit 0, `make e2e` 327 passed, the gate passed all 6.
## Where the brief and a test disagreed
- inbox_test.go:339 takes every link with `page` for a page of the list. So the links to a message (the row,
  Older and Newer) carry `from` and `size`; delete forms, Close, the way back and the pager carry `page` and `size`.

## Choices to check
- The message toolbar stays at the top, as in the picture. On a phone the search page hides the ⌘K sentence.
- The hidden-instructions box is above the fields: it says "Below is exactly what was sent".
- Copy no design gives: "Show", "Page N of M", "Select" and "Delete" as hidden column names.

## Fix round (T9-findings S1-S6, A1-A7, A9, D1-D4)
- Search has no index hint. 10,000 messages, best of 3, all match / one / none:
  with the hint 2.5 / 0.8 / 0.8ms (-race 97 / 36 / 35ms); without 8.5 / <1 / <1ms (-race 333 / 1.2 / 1.1ms).
  Matches joined to messages and sorted: 81 / 18 / 19ms (-race 6.3s / 1.1s / 1.0s).
- Field labels are 130px, as the picture and formward.css: the 120px above the first round was my error.
- At 390 the message's body keeps 26px 28px, as at 640 up.
- Columns From / Preview / Signals / Received, px: 1440: 222 / 398 / 277 / 133; 1280: 209 / 359 / 196 / 106;
  1024: 152 / 160 / 196 / 106; 768: 162 / 136 / 118 / 106. At 768 "Contains hidden instructions" takes 3 lines.
- Home, forms and settings at 1280, 768, 390, old build against new: only the time on Home changed
  (15 to 12.5px, and the name beside it gets 5 to 6px).
- 390: rows' words at 74, 14px over and under, 10px from the box to "0 selected", target 44x44, no bin.
- tdd.sh red was recorded after the code, with the 8 source files put back to 22042cb and then restored.

Pictures: planning/qa/phase-1/T9/.

## Second fix round (T9-findings2 B1-B8, D5-D7)
- B1: "" stood both for a field without a name and for "no such field". `filledIn` gives `key, ok`, and is the only
  search for a field: the name, the email, the text and the preview ask it.
- B2: SQLite looks up every part of a phrase, and the limit counted typed words. `ftsQuery` counts parts; a part that
  comes again inside another word is looked up again, so 50 repeats count too, and the phrase ends there. 21 letters of
  Go are marks to SQLite (`unindexed`); searchparts_test.go compares the two over all of Unicode, also after an upgrade.
  1 MB / a short one: `boxes.boxes…` 22 / 7ms, different words with dots 13 / 0.2ms; reading 1 MB alone is 14-19ms.
- B3: the list was asked for only by an answer that was shown, and the others were aborted. Now each answer asks for it.
- B4, B5: `cut` folds blanks and cuts in one pass that stops at the limit; `wholeSigns` steps back. Beyond the list of B4,
  also the parts of a Korean letter and joined Indian letters (submissions_sender_test.go).
- B6: the part before the last "@" is escaped by itself. B7: inbox_test.go has it. B8, D7: nothing changed.
- For T10: `Field`, which `splitSubmissionFields` gives back, is declared in submissions_reader.go:18 and moves along.
- Gate: twice red at 5/6 for time alone, with no failed test. Alone under -race, on a busy computer (load 15-30):
  typed_test.go `TestACutNeverSplits…` 7.8-10.3s, listed_test.go:229 `TestAPageOfTheLongestMessages…` 6-11.9s (6.4-9.7s
  on the code before). Both stand at the limit of 10s: for the test author to mark as slow or make faster.
