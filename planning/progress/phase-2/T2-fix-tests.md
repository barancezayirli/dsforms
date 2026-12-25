# T2 · fix round, tests stage

The first note is `T2-tests.md`. Everything here is ORG-AC10 or ORG-AC29.

| Finding | Test | Now |
|---|---|---|
| B1 the rule itself | `internal/urlsafe`: `TestAnAddressIsJudgedAsItIsSent`, `FuzzAnAddressIsJudgedAsItIsSent` | red |
| B1 `next`, on an install and in an organization | `leads_test.go`: `TestSigningInLeadsOnlyToAPlainAddressOfTheApp` | red |
| B1 `_redirect`, and the address of a form or waitlist | `TestAPostLeadsToAPlainAddressOrToThePageOfItsForm` | red |
| B1 the address an app gives | `TestAnAppIsAnsweredOnlyWhereItSaidItIs` | green, seen red |
| R1 | `TestWhatIsTypedInAnAddressIsNotSentOn` (every GET and POST route with a part of its own), `TestAnActionOnAFormThatIsNotThereSaysSoAtOnce` | red |
| R2 | `TestWhatGoesWrongAtAPublicAddressNamesNoOrganization`, `TestAnAddressWithSomethingElseInPlaceOfAnOrganization` | red |
| R3 | `TestWhatHasLinksIsGivenItsRoot`: every type with a `Root`, in every package | red: `main.go` |

A rough build in a clone turned all green with the whole suite. 18 of its rules broken one by one were each noticed.

## internal/leadsto

New, for tests alone. `Header` is what `http.Redirect` sends of an address; `Place` is where a browser goes with it, held to what Node's `URL` answers; and the lists every redirect is held to. A new address goes into a list there and reaches all tests above.

## For the builder

- No stubs. No signature is fixed; `ErrorPage` may keep its own.
- A `#` stands before the `?` like any other letter: `http.Redirect` cleans the path with it. A path that is sent below the folder can still go up by encoded dots.
- `TestWithin` also refuses dots in the path as it was typed.
- The page has a root when the path of the request is the root or goes on with a slash after it: `/o/acmee` is not below `/o/acme`.
- At a public address the program of an organization answers letter for letter as an install: also `/success` with a broken template, and `/oauth/authorize` when no sign-in can be read (503) or its page breaks (500).
- `main.go`: `Root: root` with a `root` that is empty on an install. `Root: ""` is not taken, so that T5 finds one place.
- "Read all" and "bulk delete" look the form up first: for one that is not there the answer is the 404 itself, and no notice waits for the next page.

## Questions, with my pick

1. Signed out, `/oauth/authorize` of an organization's program leads to the sign-in page of that organization, as before. No test here fixes it. Pick: T9 decides where an app's question asks for a sign-in.
