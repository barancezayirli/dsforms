# T11 quarantine: the build

Commit 59916cd (code and pictures). Pictures: `planning/qa/phase-1/T11/`.

## State
- `go test ./...` passes; `make e2e` 352 passed, the three never-green tests among them.
- The gate stops at step 1, `wf test-check`: the `question_test.go` entry waits for test-author. Steps 2 to 6 pass when run one by one.

## Measured at 1440, the picture's width (mine / design)
- Numbers strip 1160x139 / 1160x139. List card 670 / 670. Panel 474 / 473. Bar 47 high / 46.
- Rows: five signals 102 / 101, two signals 74 / 73.
- Reason box 422x123 / 421x116. Its code line 41 high / 35.
- Panel buttons 207x33, the wide ones 422x33; on a phone 44 to 46 high. The picture stops above them.
- Rules: columns 670 and 474 / 670 and 473.
- A 200-letter address: page width = window at 1280 and 390. At 1280 card 848-1258, name 874-1232, list 258-832, From 318-464, score 682-738, form 738-806.

## Differs from the picture or the note, and why
- Fields before the text (the brief). The bar has "Not spam" and "Delete", not "Confirm spam".
- The reason boxes are written in two templates: the part list is fixed.
- Opening a held message changes nothing, so the list is not brought up to date.
- On a phone CSS puts the panel above the list, so Tab order there goes list first.
- On a phone the bar wraps to two lines inside its round shape; it is the inbox's part.
- The bar posts to a new address, `/admin/quarantine/picked`, with a named button.
- The rules handlers are `quarantine_rules.go`, so they get the strict review level.
- `internal/handler/quarantine_test.go` is 847 lines, over 750; it is the test stage's file.

## Copy no design gives
- "Nothing to show" over "This submission is no longer held. It was given back to its form, or deleted."
- "That submission is no longer held." / "Those submissions are no longer held."
- "1 submission is back in its form, unread. Its notification is on its way." / "N submissions are back in their forms, unread. Notifications that were held back are on their way."
- "Delete 1 held submission? This cannot be undone."
- "That rule already exists." / "That rule could not be saved."
