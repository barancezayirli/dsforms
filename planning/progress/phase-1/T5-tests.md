# T5 · tests stage

Commit: the one with `Tests: T5`. Stubs: `Base.NotFound` (panics). `handler.Pages` is filled in, since the tests read it; `main.go` still has its own two lists.

| Item | Test | Now |
|---|---|---|
| T5-AC1 | `look_test.go`: `TestEveryPageIsMadeFromTheSharedParts`, `TestMainKeepsNoListOfPages` | red |
| T5-AC1, AC2 | `TestTheGuardOfTheLook`, 50 rows of what fails the guard | green: it tests the guard |
| T5-AC2 | `TestThePartsAreTheOnesOfTheDesign`, `TestAPartShowsWhatItIsGivenAsTyped` | red |
| R15, AC39 | `visit_test.go`: `TestEveryLinkOnEveryPageLeadsSomewhere` (65 addresses), `TestTheMenu` | green, hold today |
| AC16 | `TestTheDefaultPasswordWarning` red; `TestANoticeIsShownOnce` green | |
| AC17 | `internal/handler/auth_test.go`: `TestTheSignInPage`, `TestTooManyWrongTries` red; `TestAWrongPasswordAndAnUnknownNameLookTheSame`, `TestSigningIn` green | |
| AC25 | `TestAnAddressThatDoesNotExist`, `TestAPageThatBreaksWhileItIsMade`, `TestSomethingThatIsGone` | red |
| AC29, D5 | `TestTheThankYouPageIsTheVisitorsOwn`, `TestABrowserFromBefore…`, `…HasTheNewName`, `TestNothingWaitsForT5` | red |
| R10 | `e2e/look.spec.ts`, one test a page against `support/today.ts`; the side panel; `TestAPieceForTheSidePanel…` | green, hold today |
| AC30, R13, AC16, AC17, R10 (old menu setting) | `e2e/look.spec.ts` | red, but "said above the fields" and the keyboard on a wide screen |

Each green one went red on a broken line in a throwaway copy, where a rough build turned the browser tests green, but for "Close reader" below. The new spec adds about 13 s to the browser suite.

## For the builder: what the tests fix

- A part's class has the part's name (`notice`, `field`). Values: Title, Text (page-head, empty, question), Kind, Text (notice), Label, Name, Value, Hint, Error (field), Name, Email (person), Label, Value (number), Text (code), Title (bare-start). Put `parts.html` in `TemplatePartials`.
- Four headings in `app.css`, alone on a comment's first line: Tokens, Layout, Parts, Pages. A rule in Parts starts with a class of §3a (`btn`, `tag`, `card-…`); the icon, the sidebar and the header go in Layout, what only unmoved pages use in Pages.
- What opens the menu on a phone and collapses it is called "Menu" (any name with that word). Closed, the menu can't take the focus. The menu stays the first `<nav>`, in the `<aside>`.
- Exact words: "The default password is still in use.", "Change it now", "The session could not be ended on the server. Sign in and change your password to end it.", "15 minutes", "Page not found", "Something went wrong", "came through".
- `formward.css` hides "Close reader" on the message page: leave that rule to T9, or the page has a link nobody can use.
- `tokens.html` uses `--accent`, which no stylesheet defines: a bug of today, found by the guard. Fix the name there.
- Constants for the old cookies are in `internal/oldname/kept.go`; the four `Until: "T5"` entries go or lose their date.

## For the ui-checker

shell.nav.1-5, 8-11 and auth.signin.1, 3-6, error.pages.1, 3, public.thanks against the pictures, light and dark, at 1280 and 390: spacing, type, icons, the shadow of a sheet, focus rings, a notice's place, reduced motion. No address leads to the 500 page: break a template in a throwaway build.

## Decided

- A page's words are checked at 1280, 768 and 390; column headings not on a phone, where a table is a list.
- The older check of the phone rules' classes in `main_test.go` is now part of the guard, which reads every rule.
- The guard can't read: a style or colour a script sets, system colours. What else it can't read fails.
