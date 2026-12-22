# T9 build: a form's inbox, a message, and search

Commits: 27831a1 (code), 40ffb01 (pictures), and the note after them. No test changed.

## State
- `go test ./...` exit 0; `make e2e` exit 0, 324 passed.
- Gate exit 1 at step 5: only tests over slow_limit=10s, at load 23 to 28 on 16 cores (one of them, run alone, 5.4s).
  Steps 1 to 4 pass. Step 6 (e2e-changed) did not run; the full `make e2e` did. 6ae224f on feature/phase-1
  changes this time limit and is not in this branch: run the gate again after the merge.

## Where the brief and a test disagreed
- inbox_test.go:339 takes every link with `page` for a page of the list. So the links to a message (the row,
  Older and Newer) carry `from` and `size`; delete forms, Close, the way back and the pager carry `page` and `size`.

## Choices to check
- Search walks `idx_submissions_created_at` (internal/store/search.go): without it the 10,000-match search took
  11s under -race. A rare word reads the whole index, not the messages.
- The message toolbar stays at the top, as in the picture.
- Field labels are 120px wide (picture); formward.css says 130px.
- On a phone the search page hides the sentence about ⌘K.
- The hidden-instructions box is above the fields: it says "Below is exactly what was sent".
- A preview with no `message` shows the other fields, in search and on Home too.
- Copy no design gives: "Show" (Rows, without a script), "Page N of M" (the brief's example), "Select" and
  "Delete" as hidden column names. "Signals" is today's heading.

## Measured (design / built)
- List row at 1280: 64 / 64. Bar: 47 / 47. Number strip: 140 / 139.
- Panel: 640 / 640. Field labels: 120 / 120; one field to the next: 33.
- At 390 a row stacks: 98 to 138, by how much it holds.

Pictures: planning/qa/phase-1/T9/.
