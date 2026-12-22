# T10 · build stage

Commits: `af89bd0` internal/sender · `bd2b74c` internal/letter · `1132745` mail · `e32d183` the four emails · `409c286` docs · `63b4a55` two measures and the pictures.
At `63b4a55`: `go test ./...` green, run-gates.sh exit 0, `make e2e` 328 passed. No test was edited.

## Decisions
- `Letter` has two fields more than the design's: `Mark` (the round "f" beside our own name) and `Quoted` (a visitor's text sits in a box, an owner's does not). `internal/letter/letter.go`.
- The time and IP address stand under the button: "Received on Jan 2, 2006 at 15:04 UTC from <ip>." (`internal/mail/new_message.go`).
- The text of a message is cut by `sender.Excerpt`: at a whole word, and inside a word only when it is longer than 100 characters.
- An address with a second "@" or a line break inside it is refused with its reason (`bareAddress`, `internal/mail/message.go`).
- The daily list reads each form's name with `GetForm` (added to `DigestStore`), once per form; a form that can't be read is shown by its id, as on the quarantine page.
- Reasons in the daily list are `heldRow.Rules()`, so each is named once.
- A look that changes in `static/app.css` is changed in `internal/letter/letter.html` too; its comment lists the tokens.

## For the ui-checker
Pictures: `planning/qa/phase-1/T10/`, 1280 and 390, light and dark, in Chromium. The digest with many held is the 50 newest of 123.
Measured at 1280 (design at 1440, so x less 80): card 560 wide at x 360 (design 560), top 74 (74), 73 for a waitlist (73);
field values 146 from the names (148 to 152), at 390 93 (88); button top 380 few (380), 549 many (549);
card height, few 427 (383) and many 618 (595), both taller by the time line; digest few 520 (519), at 390 570 (573); waitlist 243 (242).
Known differences: the time line, "are waiting", the app's words for reasons, no "Leave the list", no "Made with Formward".
