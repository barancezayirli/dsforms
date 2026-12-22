# T14 · tests stage
Stub: `templates/form_gone.html` (an empty page) and its line in `handler.Pages`. Green on a rough build, each break of it red.

| Item | Test (visitor_pages_test.go unless said) | Now |
|---|---|---|
| AC41, R17 | `TestWhoPostsToAFormThatIsGoneIsToldSo`: gone, never there, hostile addresses, five bodies, form and waitlist | red |
| AC42, T14-3, T14-5 | `TestWhoAsksForJSONGetsItAndEverybodyElseGetsAPage`: 13 Accept headers; what is there answers as before | red |
| T14-4 | `TestEveryRefusalSaysWhatToDo`: 13 refusals, each its sentence; a program gets today's bytes | red |
| AC41, T14-1 | `TestWhatCannotBeStoredIsSaidNotToBeSent` (each query refused), `TestABusyDatabaseSaysWhenToComeBack` (503), `TestAFormDeletedWhileAPostIsUnderWay` | red |
| D20, T14-6 | `TestTheAddressOfAFormSaysNothingOfWhetherItIsThere`: seven methods, byte for byte (B4, R5) | red |
| T14-6 (B1) | `TestOnlyThePagesForVisitorsMayBeFramed`, `inAFrame` read by `TestEveryPageThatBreaksSaysSomethingWentWrong`, e2e/frame.spec.ts | red |
| T14-1 | `TestASignUpThatIsNotKeptAtTheEndIsNotTaken` (R1: red for B2's words alone), internal/store/busy_test.go (R4, green) | |
| T14-7 (R6) | `TestWhatAPersonCannotSeeChangesNoAnswer`: 30 kinds of post to `/f/` and `/w/`, the field filled in three ways, against without it; who is on a list is answered as somebody new, in eight spellings | red |
| R17, T14-2 | `TestABrokenPageForVisitorsStillNamesNobody`; `TestEveryPageThatBreaksSaysSomethingWentWrong` (visit_test.go) | red |
| T14-4 | `TestAProgramThatAsksTooOftenIsToldAsBefore`: the limit of `/mcp` and `/oauth/*` | green |
| AC41 | e2e/look.spec.ts, "a form that is gone": both themes, three widths, axe | red |
| AC4 | `TestVisitorsAreAnsweredAsBefore`, `TestAnEmailGoesToTheAddressOnThePage`: changed, see the first commit | green |

## For the builder, second round (what the first needed is in T14-build.md)
- B1: a page of `inAFrame` has no `X-Frame-Options` at all, its few plain words neither; a new page fails until it is on that list. When success.html
  breaks, the answer is 500.html, which keeps DENY: take the header away only once the page is made. The Content-Security-Policy stays as it is.
- B2: "Go back to the form" in each sentence but gone and nothing read. Never "browser", "returns" or "still", but for B5's "may still".
- B4, B5: the decided sentences, word for word. R2: both address sentences end with "If this happens again, tell the owner of the website."
- R5: `Allow` is one header, `POST`. chi adds each method of a route to it, so a route for GET alone gives "GET, POST" to the others.
- T14-7: look at the field after every check, before `Decide` (it counts posts by computer) and before a rule is counted. On `/w/` the answer is the next place and
  `already_joined: false`, and the address is never looked up (R6 corrected); when the place can't be read, the answer for what is not stored. The field never counts as one
  of the form's: with it alone, filled in, empty or absent, `/w/` says that nothing could be read (today not when it is there and empty).

## Where T14 meets F3 (visitor_restore_test.go; `store.Busy` is what decides between 503 and 500)
- M1 `TestAVisitorWhoseTurnDoesNotComeIsToldSo`; M2 `TestAVisitorWhileTheServiceHasToBeRestarted`: the guard also has to let through `/static/*` (the page's look) and
  `/success`; M3, M4 `TestAVisitorAtAnyStepOfARestore`, `TestAPostDuringARestoreIsKeptOrRefused`, internal/backup `TestAWriteBegunAtAnyStep`, store busy_test.go.
- M4, F3's own: store open_undone_test.go. `connector.Connect` looks at the name alone, so a connection that opens while a restore comes and is undone keeps the file that is
  gone, or one file with the other's log; the "undone" steps test fails now and then for it. Rough: refuse once the pool is closed, open again when the file's ctime moved.

## For the ui-checker (light and dark; 1280, 768, 390; there is no picture of error.pages.2: the brief, and /success beside it)
Post from any page: `<form method="post" action="http://127.0.0.1:PORT/f/ID"><input name="message">`.
- Gone: ID `gone`; `/w/gone` for a waitlist. Empty: a form that is there, and no field. Address: a field `email` with `x`.
- Too long: 70,000 letters. Not readable: `curl -H 'Accept: text/html' -d 'message=%zz'`. Too many: `RATE_BURST=1 RATE_PER_MINUTE=1`, post twice.
- Not stored, 500: `CREATE TRIGGER t BEFORE INSERT ON submissions BEGIN SELECT RAISE(ABORT,'x'); END`. Busy, 503: `BEGIN IMMEDIATE` in `sqlite3`, held open.
- Opened: `/f/ID` in the address bar. In a frame: e2e/frame.spec.ts has a small website for it.
