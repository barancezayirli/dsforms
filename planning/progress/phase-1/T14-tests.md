# T14 · tests stage

Commit: the one with `Tests: T14`. Stub: `templates/form_gone.html` (an empty page) and its line in `handler.Pages`. All tests
were green together on a rough build in a throwaway copy, and 30 breaks of it each turned one red.

| Item | Test (visitor_pages_test.go unless said) | Now |
|---|---|---|
| AC41, R17 | `TestWhoPostsToAFormThatIsGoneIsToldSo`: gone, never there, hostile addresses, five bodies, form and waitlist | red |
| AC42, T14-3, T14-5 | `TestWhoAsksForJSONGetsItAndEverybodyElseGetsAPage`: 13 Accept headers; what is there answers as before | red |
| T14-4 | `TestEveryRefusalSaysWhatToDo`: 13 refusals, each its sentence; a program gets today's bytes | red |
| AC41, T14-1 | `TestWhatCannotBeStoredIsSaidNotToBeSent` (each query refused), `TestABusyDatabaseSaysWhenToComeBack` (503), `TestAFormDeletedWhileAPostIsUnderWay` | red |
| D20, T14-6 | `TestTheAddressOfAFormThatIsOpenedIsAWrongAddress`; today 405 and an empty page | red |
| R17, T14-2 | `TestABrokenPageForVisitorsStillNamesNobody`; `TestEveryPageThatBreaksSaysSomethingWentWrong` (visit_test.go) | red |
| T14-4 | `TestAProgramThatAsksTooOftenIsToldAsBefore`: the limit of `/mcp` and `/oauth/*` | green |
| AC41 | e2e/look.spec.ts, "a form that is gone": both themes, three widths, axe | red |
| AC4 | `TestVisitorsAreAnsweredAsBefore`, `TestAnEmailGoesToTheAddressOnThePage`: changed, see the commit | red |

## For the builder

- The template takes `Title`, `Text`, `AssetVer`; parts `bare-start` (with `NoIcon`) and `empty` without a link. No `<a>`, form or script.
- Words the tests look for: "message was not sent" or "sign-up was not sent" (or "did not arrive"); gone: "no longer", never "try again";
  not stored and too many: "try again"; all but gone: "back" (what they typed is still there). Too much: "too long"; not readable: "read"; empty:
  "empty" or "nothing"; an address missing or wrong: "email address", two different pages. Never why: no database, server, restore, deleted.
- Waitlists say sign-up, also when there are too many.
- One rule: `Accept` contains `application/json`. `writeJSON` is in waitlist_submit.go. 404 and 500 are new JSON, `{"error": "…"}`; the 404 has
  "not found". The 400s stay bare text for a program: that is what 1.3.0 answers, and the recording holds it.
- Too large and not readable are both 400 today and stay so; `*http.MaxBytesError` tells them apart.
- Busy: 503 and `Retry-After` in seconds. The driver's error has `Code()`, and `Code()&0xff == 5` is busy. That belongs in `internal/store`.
  F3 has an error of its own for it (`errBusy`, internal/store/queue.go), which keeps SQLite's: agree on one at the merge.
- `CreateEntry` (internal/store/waitlists.go:127) stores the sign-up and then asks for the position. When that fails, the sign-up is there
  and the visitor is told it is not; the next try finds it, so no confirmation is ever sent. Both belong in one transaction.
- `rateLimitMiddleware` also stands before `/mcp` and `/oauth/*`: those keep their words. main_test.go calls it with the limiter alone.
- When the page can't be made: its own words as text, not `500.html`, which names Formward.
- main.go may not name `form_gone.html` (`TestMainKeepsNoListOfPages`). A new file in internal/handler needs a name that `sensitive=`
  matches, such as `submit_refused.go`.
- docs/waitlists.md:68 says a sign-up is answered with "invalid email": true for a program only.

## For the merge with F3 (Mode: add)

`Restart.Guard` answers a visitor's post with "Restart the service…" as bare text; and a post during a restore is to answer 503 with the page.

## For the ui-checker (light and dark; 1280, 768, 390; there is no picture of error.pages.2: the brief, and /success beside it)

Post from any page: `<form method="post" action="http://127.0.0.1:PORT/f/ID"><input name="message">`.
- Gone: ID `gone`; `/w/gone` for a waitlist. Empty: a form that is there, and no field. Address: a field `email` with `x`.
- Too long: 70,000 letters. Not readable: `curl -H 'Accept: text/html' -d 'message=%zz'`. Too many: `RATE_BURST=1 RATE_PER_MINUTE=1`, post twice.
- Not stored, 500: `CREATE TRIGGER t BEFORE INSERT ON submissions BEGIN SELECT RAISE(ABORT,'x'); END`. Busy, 503: `BEGIN IMMEDIATE` in `sqlite3`, held open.
- After each: Back in the browser, and what was typed is still there.
