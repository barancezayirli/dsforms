# T35 · the test stage

Branch `phase-4/t35-happened`, from `phase-4/base-w2`. All 16 cases have a test, each is red on a stub or an assertion.

## Where they are
- `internal/store/happened_test.go`: `RunsOf`. `internal/mcpserver/happened_test.go`: what an agent reads (case 9).
- `happened_test.go` (cases 1, 3 to 8), `happened_again_test.go` (10 to 13, 16), `happened_stop_test.go` (14), with the driver in `happened_support_test.go`.
- `hosted_happened_test.go`: hosted's one sentence, page, agent and log (7, 8), the plan (15), a member, another organization (16). `internal/handler/happened_test.go`: somebody who may only read (16).
- `e2e/happened.spec.ts` (2, 10, 12), 1280 and 390, with and without scripts, install and hosted. The states in light and dark and by keyboard: `support/pages.ts`, `support/service-pages.ts`. The press: `support/actions.ts`.
- The new address is on each list of addresses: roles, apart, apart by form, waiting, log ids, questions, root.

Stub: `internal/store/happened.go`, alone. Nothing new is stored: all is read from `runs`, and `steps` for off and removed.
All of it was seen green against a rough build that is thrown away, my own tests six times over. Not run: any whole suite, `-race`.

## Defaults
- (default) `POST /admin/forms/{formID}/submissions/{subID}/runs/{runID}/again`, for who may mark; it leads to the message and keeps the place in the list (`?from=2&size=50`).
- (default) The section is a heading and a list with one item for each step; the sign of one that was done is called "Done"; times as drawn, `Dec 21, 04:19`.
- (default) `get_submission` gets `steps`: `kind`, `result` (done, failed, waits, left_out), `at`, `next_try`, `reason`, `step_now` (off, removed). An empty list where there are none, an error where they can't be read.
- (default) One that waits after a failed try says why that failed, beside when it is tried next.
- (default) A message that is gone or in quarantine is answered "not in the inbox"; a run that is not of this message and form is a 404.

## Nobody drew these: for the owner
Tests ask for the facts and for no words. Drawn are an email and Slack that were done, and one that failed.
- a line that waits: for its first try, for a later one; a line that is being tried
- a line that was left out, for each reason: switched off, removed, no mail server, not in the plan, emails used up, the address has not said yes, spam
- a line whose step is off or gone since; Discord and a webhook; an email that goes to a colleague and not "to you"
- "could not be read"; the answer to "Try again" when it is under way, was done, could not be noted, or the message left the inbox
- the message on a phone: `planning/design/batch-1` has it for a desk only

## Questions, with my pick
1. Killed while the one try is under way: does it end as failed with its button, or is it tried anew? Pick: failed, as T32 has it (E5), or it could arrive twice. The kill test kills before the try begins.
2. Case 7 wants nothing of a refusal in hosted's log. T13 of phase 2 keeps there why our own mail server refused, without the address. Pick: T13 stays; the test bans all that a chat or webhook answered, and every address.

## For the builder
- T32 keeps "The mail server refused it". A hosted page may not speak of a server (ORG-AC29), so it needs other words there; the state in `service-pages.ts` is red until it has them.
- Known red on this base: the visitor's 422 page and the `sensitive=` list. They are not of this task.
