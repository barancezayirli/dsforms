# T12 · tests stage

The commits with `Tests: T12`. Stubs: `handler.Asking`, `(Asking).Reached`, `handler.WaitingNow`, `(Asking).Waits` (`internal/handler/limits_box.go`), `(*hosted.Organization).Plan` (`internal/hosted/plan.go`); `More` has a new field `Organization`. No skips. Red: `tdd.sh red -- go test <package> -run '^Name$'`, and `make e2e E2E_ARGS="plan.spec.ts limits.spec.ts agents.spec.ts"`. A rough build in a throwaway copy made them green, and 36 of its lines were broken one at a time: a test failed for 34. The other two change nothing that is asked for: HEAD, which these routes do not take, and a page that is silent when it can't read what came in but says it at the next look.

| Item | Tests (root unless named) |
|---|---|
| R16, D6: the page of the plan | `internal/hosted/plan_test.go`; `hosted_plan_test.go`: who may open it, an install has none; `e2e/plan.spec.ts`: far, near, over, exception, light and dark, and the walk |
| AC18, D4: the one box | `internal/handler/limits_box_test.go`, `limits_agents_test.go`; `hosted_plan_test.go`: a form, the last place taken by somebody else, an invite; `e2e/limits.spec.ts` |
| AC19, R13, D3: what waits | `hosted_plan_test.go`: once and alike on Home, forms, a form, a waitlist; by day; when it can't be read. `hosted_waiting_test.go`, `hosted_sentences_test.go` |
| AC20: what came in | `hosted_let_in_test.go`: once to each person, a waitlist, the emails, a look that nobody had, in trouble |
| AC21, R14: "Not spam" and the hidden text | `hosted_release_test.go`, `hosted_sentences_test.go`, TestTheHiddenPanel… |
| Words of whoever runs the server | `hosted_runner_words_test.go`: pages in five states and in trouble, emails, tools, the default threshold; the list of what may be said has its reasons there |

Green today, each seen to fail on a broken line: TestAnInstallHasNoPlan, TestNoEmailSpeaks…, TestHowManyWaitIsSaid…, TestTheOpenMessage…, TestNothingShowsWhatWaits.

## For the build

- A page is new in four lists of the program: `handler.Pages`, `pageMarkers`, `populatedPageData` (its data is best a type of package handler, as `MembersData`), `navGroups` ("plan" under System); and the route `may(roles.SeePlan)`.
- What came in is said once to each person who sees the form. My pick, with no new table: a column on `forms` and `waitlists` with the releases and who was told, written in the write of `ReleaseWaiting`. The tests pin only what a person sees. New columns are in the lists of `internal/store` (schema, kinds, work, failing, waiting reads) and in `columnsSince`: `Test change:` lines.
- `static/panel.js` asks for the page again behind an open message, with `Sec-Fetch-Dest: empty`: that, a prefetch and HEAD tell nobody.
- What a template says on the service alone goes into `ofThePlan.partsOf` (`e2e/support/hosted.ts`), and what no browser comes to into `unseen` of `e2e/plan.spec.ts`, with why: agents or email switched off for all is such a state.
- `organizations.spec.ts` sees "No place is free for another one." in the box of today; `members.go` says it a second time, which is then seen by nobody. Give that place the box too.
- An over-full row differs by more than its colour: the number is bold, as drawn. `Tests: T12` compares the colours in both looks.
- `Exceptions` hands out the reason, which only the commands may read (`layout_test.go`): the page needs a reader of the last day alone.
- Not run here: `T2-same.go 4bc36a6 HEAD`, and the coverage of each package on the real build.

## Settled, unless the owner says otherwise

- One owner is ", the owner,", as drawn; several are ", an owner,"; from the fourth on "a, b, c and 2 more, an owner,".
- No "Upgrade" anywhere, in the box for agents neither. No number is claimed for a month that was not full or can't be read.
- Tools have one text for an install and the service, so a tool's words change on an install and its pages' do not.
- "The mail server said: …" stays: it is why an address of theirs was refused.

## For later tasks

- T13: `cameIn`, `waitsSince` (Go), `waits` and `cameIn` of a form (browser); a release in pieces is one sentence with the sum.
- T14: `hosted.allows`, `hosted.excepts`; `everyRole`, `asksUs`.

## After the build

- `wf test-check` said ok before anything was judged: each commit of the build has `Tests: T12`, so the check began at the last of them. The changes were read by hand from 451ae994 on, and accepted: the sentence of the users' box, the two columns, `TellCameIn` in trouble, `hostedfolder`, the lists of the browser tests, the direction of the plan's sentence.
- The upgrade: TestEveryRowIsKept (files of 1.1.0 and 1.3.0: every old row as it was, the new columns empty, no other column), `internal/store/testdata/schema-*.txt` and TestAnInstallGainsOnlyWhatTheDesignNames. An old row that is changed, a column too many and one that is not empty each fail there.
- Red for the build: TestWhatWaitsReadsAsEnglish (`internal/handler`), TestNobodyIsAskedToInviteWhereTheyCanNot (root).
- `planning/designs/phase-2-organizations.md` §2 says what an install's file gains "and nothing else"; the two `came_in` columns are not in it, nor those of T13a.
