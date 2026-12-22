# T14 · build stage

Commits: the build, with its screens in `planning/qa/phase-1/T14/` (12 states, 1280 and 390, light and dark).
Passes: `go test ./...`, `make e2e` (422). The gate: see the report.

## What the next agent needs
- One place for what a visitor is told: internal/handler/submit_refused.go (`turnedAway`, `VisitorPages.refuse`).
- The limit on posts: `limited(limiter, h.TooMany)` in main.go; `rateLimitMiddleware` keeps the words for `/mcp` and `/oauth/*`.
- `store.Busy` (internal/store/busy.go) reads SQLite's code only.

## Decisions
- A visitor's page is written by `writeVisitorPage` (submit_refused.go), the one place that lets a page stand in a frame.
- `trapped` (submit.go) is the one look at the hidden field, after every check; `/w/` then answers as a new sign-up
  (`CountEntries`+1) and never looks the address up.
- `NotAPost` answers every method but POST. A method chi does not know gets its own 405 without `Allow`, as before.
- No picture of error.pages.2 exists and no design gives the words: all the copy is (default).
- A waitlist post with no fields at all gets "Nothing could be read", not "fill in your email address";
  a program still gets "email is required" (visitor_unread_test.go).
- `CreateEntry` stores and counts the place in one transaction.

## For the merge with F3
- F3's queue gives up with `errBusy` and no SQLite error: add `errors.Is(err, errBusy)` to `store.Busy`,
  or that case answers 500 and not 503.
- `Restart.Guard` answers a visitor's post in bare text, and a post during a restore is to answer 503 with the page.

## Seen, not changed
- Neither `/f/` nor `/w/` reads a multipart post (as before): such a form gets "Nothing could be read" (T17).
