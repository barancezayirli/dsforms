# T2 · tests stage

One commit with `Tests: T2`. All of `root_test.go` runs two organizations (`/o/acme`, `/o/acme-2`) and an install over the same data.

| Case | Test | Now |
|---|---|---|
| AC29 before and after | `T2-same.go`, below; `TestAnInstallKnowsNoOrganization`; the old tests, whose addresses stay as they were | 0; green, seen red |
| AC10 every page, every part | `TestEveryAddressOnEveryPageKeepsTheOrganization` (every GET route by its links, also as a piece), `TestEveryActionLeadsBackIntoItsOrganization` (every POST route), `TestWhatGoesWrongIsSaidInTheOrganization`, `TestAnUploadIsReadWhole…`; handler: `TestEveryPartOfAPageKeepsTheRoot` | red |
| AC10 the guard | `root_guard_test.go`: `TestNoAddressOfTheAppIsWrittenWithoutItsRoot` red (146 places); its 55 fixtures green; `TestWhatHasLinksIsGivenItsRoot` red | |
| AC10 a notice | `TestANoticeIsShownInItsOwnOrganization` | red |
| AC10 where it goes back to | `TestSigningInComesBackToTheSameOrganization`, `TestAnActionLeadsNowhereABrowserNames`, `TestNobodyGetsIn…WithoutSigningIn` | red |
| AC10 something else for an organization | `TestAnAddressWithSomethingElseInPlaceOfAnOrganization`, `TestAnAddressWithoutTheOrganization…`; urlsafe: `TestTheRootOfAnOrganizationIsMadeOfItsIDAlone`, a fuzz test | red |
| AC10 example code, no script, `/o/<org>` | `TestWhatIsPublicHasNoOrganization`, `TestWithoutAScriptEveryStepStays…`, `TestTheRootOfAnOrganizationIsItsOverview` | red |
| AC10 emails | `TestTheButtonOfAnEmailOpensTheMessage…`; mail: `TestTheEmailAboutAMessageLeads…`; handler: `TestTheDigestLeads…` | red |

A rough build in a clone turned all green, and the whole suite with it; of 29 lines broken there one by one, 26 were noticed; the other three changed nothing that can be seen.

## The proof for an install (gives 0; run from the root)

    go run planning/progress/phase-2/T2-same.go <the Tests: commit> <head>

It builds both, starts them on the same old data, and compares about 1,500 answers and the emails; it names a route it did not ask for. A blank in a page, another path of a cookie and a blank in an email each gave 1. A script or stylesheet that changed is no difference.

## For the builder

- Stubs: `urlsafe.Root` panics. Fields nobody reads yet: `Base.Root`, `PageData.Root`, `LoginData.Root`, `Digest.Root`, `mail.Mailer.Root`, `serverDeps.root`. `routes()` with a root answers `/o/<id>/admin/...` itself: `/success`, `/static`, `/f`, `/w`, `/mcp`, `/oauth` and `/healthz` stay without.
- One way to write it, or the guard stops: `{{$.Root}}/admin/…` or `(print $.Root "/admin/…")` in a template, `x.Root + "/admin/…"` in Go. A part that is given a `dict` needs `"Root" $.Root` in it (`rule-button`). The patterns in `routes.go` and lines of the log are free.
- Easy to miss: the 404, 500 and 503 of `router.go` and `ReadableForm`; both `RequireAuth` (signing out has its own); `readsItsOwnBody`, which looks at the path; the notice is cleared where it was set.
- The old tests call `flash.Set`, `RequireAuth`, `ErrorPage`, `newRouter` and `ReadableForm` as they are. Another signature: a `Test change:` line each, for the call alone.
- `AGENTS.md` §6 gets the rule of the root and where its guard is.

## Questions, with my pick

1. An id is letters, digits, `-` and `_`, 64 at most (`urlsafe.Root`). Pick: T3 makes ids that fit.
2. The program of an organization answers `/admin` without one with "page not found". Pick: yes; the old links are the front door's (T5).
3. After signing in, a `next` outside the organization leads to its Forms, as today without one; only `/oauth/authorize` is let through. Pick: yes.
4. No browser test has a root: nothing starts the built program with one before T5. Pick: T5 adds the two tabs to `e2e/`.
