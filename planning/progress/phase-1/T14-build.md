# T14 · build stage

Commits: the build, with its screens in `planning/qa/phase-1/T14/` (10 states, 1280 and 390, light and dark).
Passes: `go test ./...`, `make e2e` (419). The gate stops at 5/6 on slow_limit, no test failed (load 80-150);
`TestAnActionHitsTheOpenMessageAndTheListStaysOnItsPage/Delete` takes 5.9s alone.

## What the next agent needs
- One place for what a visitor is told: internal/handler/submit_refused.go (`turnedAway`, `VisitorPages.refuse`).
- The limit on posts: `limited(limiter, h.TooMany)` in main.go; `rateLimitMiddleware` keeps the words for `/mcp` and `/oauth/*`.
- `store.Busy` (internal/store/busy.go) reads SQLite's code only.

## Decisions
- No picture of error.pages.2 exists and no design gives the words: all the copy is (default).
- A waitlist post with no fields at all gets "Nothing could be read", not "fill in your email address";
  a program still gets "email is required" (visitor_unread_test.go).
- `CreateEntry` stores and counts the place in one transaction.

## For the merge with F3
- F3's queue gives up with `errBusy` and no SQLite error: add `errors.Is(err, errBusy)` to `store.Busy`,
  or that case answers 500 and not 503.
- `Restart.Guard` answers a visitor's post in bare text, and a post during a restore is to answer 503 with the page.

## Seen, not changed
- `/f/` reads no multipart post (as before): such a form gets "Nothing could be read". `/w/` reads it.
