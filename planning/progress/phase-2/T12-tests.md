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

- What came in is said once to each person who sees the form. My pick, with no new table: a column on `forms` and `waitlists` with the releases and who was told, written in the write of `ReleaseWaiting`. The tests pin only what a person sees. New columns are in the lists of `internal/store` (schema, kinds, work, failing, waiting reads) and in `columnsSince`: `Test change:` lines.
- `static/panel.js` asks for the page again behind an open message, with `Sec-Fetch-Dest: empty`: that, a prefetch and HEAD tell nobody.

## Settled, unless the owner says otherwise

- One owner is ", the owner,", as drawn; several are ", an owner,"; from the fourth on "a, b, c and 2 more, an owner,". No "Upgrade" anywhere. No number is claimed for a month that was not full or can't be read.
- Tools have one text for an install and the service, so a tool's words change on an install and its pages' do not.
- "The mail server said: …" stays: it is why an address of theirs was refused.

## For later tasks

- T13: `cameIn`, `waitsSince` (Go), `waits` and `cameIn` of a form (browser); a release in pieces is one sentence with the sum. T14: `hosted.allows`, `hosted.excepts`; `everyRole`, `asksUs`.

## After the build

- The changes of the build were read by hand from 451ae994 on, and accepted. The upgrade: TestEveryRowIsKept, `internal/store/testdata/schema-*.txt`, TestAnInstallGainsOnlyWhatTheDesignNames.
- `planning/designs/phase-2-organizations.md` §2 says what an install's file gains "and nothing else"; the two `came_in` columns are not in it, nor those of T13a.

## After the strict review

- New: `hosted_notices_test.go` (every page and the box of "Not spam"; one of anything; each question of a page refused alone; an open message when the plan can't be read), `install_questions_test.go` (what each page of an install asks), and tests beside the first ones for the rest.
- Stubs: `handler.Released` has `Took` and `Used`, `store.Released` has `Took`; `TellCameIn` takes `since`, asked only where something came in, and gives a `CameIn` with `Last`. The pages give it nil today.
- A group by `waitlist_id` keeps SQLite from the partial index, also with `waits_until <> ''`: `+waitlist_id` does not.
