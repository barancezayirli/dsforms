# T37: the tests, before the build

Commits with `Tests: T37`. Each new test was recorded red by `tdd.sh red` on the stub, on an assertion. One is green already and stays so:
`TestTheVisitorIsToldNothingOfTheWaitlist`. All were then run on a throwaway version of the whole step, outside the repository, and wrong builds of it
were tried: each was caught, but for those that change nothing that anybody can see.

## Stub to build
`store.StepWaitlist` (`internal/store/steps.go`): the store knows the kind, its target is the id of the waitlist, and nobody does it, draws it or
names it yet. What it needs: a doer in `routes.go` and in `runner` of `internal/hosted/background.go` (both, or a later try on the service finds
nobody), `theKinds` of the pages, `titles`, `Name` and `leftOut` in `internal/steps/told.go`, `stepLooks`, and the kind in what
`internal/mcpserver/happened.go` tells an agent.

## Where the tests are
- AC21, AC22, R11 on an install: `step_waitlist_test.go`; tries, a stop, a kill, a refused query and any order of things in `step_waitlist_time_test.go`;
  two at once, and something that happens between two queries of the step, in `step_waitlist_between_test.go`.
- AC21, AC22, R11 on the service: `hosted_step_waitlist_test.go` (the plan's emails, an address's three a day, the month, a later try, another
  organization's waitlist).
- AC2, AC3 and the question before a waitlist is deleted: `step_waitlist_page_test.go`, and the walks over `theKinds` in `form_steps_test.go`.
- An agent: `internal/mcpserver/happened_test.go`. The log: a row in `hosted_addresses_test.go`.
- Browser: `e2e/steps.spec.ts`, `e2e/support/actions.ts`, and the states in `e2e/support/pages.ts` (both themes, all widths, axe).

## Choices where the design says nothing (to be overruled)
- (default) The runs of a waitlist that is gone fail at the first try, as the task says. E24 of the design says "left out": the task is later.
- (default) An install without a mail server: on the list, done, "without a confirmation", as on the service without emails.
- (default) A clear no of the mail server is not tried again; the person stays on the list, and "Try again" sends the confirmation alone.
- (default) What the mail server had whole as the program ended goes again after the start, as with each step (E5): twice at most.
- (default) A confirmation goes only with its link to leave. Where the link can't be read, the step waits for its next try.
- (default) No test of a waitlist (E64), though "Send a test" is drawn beside the other kinds. `do=test` saves and sends nothing.
- (default) A step whose waitlist is gone has nothing chosen on its page; "Save action" without a choice is an error at the field.
- (default) The question names each form once, also where its step is off.
- (default) The list of steps asks once for all its waitlists. The settings of a waitlist ask one question more (`install_questions_test.go`).

## Nobody drew
The tests ask what these say and that they are safe; the owner sees a picture of each.
- The page with no waitlist yet: "no waitlist yet", a link to `/admin/waitlists/new`, no "Save action".
- The page of a step whose waitlist is gone, with others to choose from and with none, and its row in the list ("gone").
- The error at the field for a waitlist that went while the page was open.
- The titles of a line in "What happened next". Held are the words under it: "Number 41 on the list", with ", without a confirmation",
  "Already on the list", "Left the list", "No email address", "This waitlist is gone. Choose another".
- The forms in the question before a waitlist is deleted.

## Lists that the build trips by names of its own
- `TestEveryLineThatCanHoldAnAddressIsKnown` (the doer hands an error on), `internal/store/failing_test.go` (each new method of the store).

## Where it meets the tasks beside it
T36, T39 and T41: `store.StepKinds`, `theKinds` (`form_steps_driver_test.go`), `theStepPages` (`internal/handler/try_chat_test.go`), what is offered in
`form_steps_test.go`, `internal/steps/told.go`, the kinds in `internal/mcpserver/happened.go`, `e2e/support/pages.ts` and `today.ts`. Of these keep both
sides, in the drawn order: email, Twenty, Slack, Discord, waitlist, webhook, page. `goOut` and `toAddresses` pick by what a kind is: a kind that has a
test and no address needs a look there.

`e2e/support/actions.ts` had two imports called `steps` after the merge of the base, so no spec that uses it could start. It has the fix that
`feature/phase-4` has, word for word.

## Removed between two tries (decided after the first round)
`step_waitlist_removed_test.go`: the owner removes the person after a step put them on the list and before the confirmation went out. The removal
stands: the later try, "Try again" and the next start after a stop or a kill put nobody back and send nothing. The line says "Removed from the list"
(default for the words), left out, without "Try again"; who left by the link, removed since or not, has "Left the list". A step that was done keeps its
line. A new message adds whom the owner removed, and not who left. After a kill the run has no word of the first try, so the removal has to be noted
in the write that removes, or the entry has to be known as the run's in some other lasting way.

## Judged, and the reds of the review (phase-4/t37-judge)
15 wrong builds of the step were each caught. What was added is red on 3f7062b1, and green on a throwaway fix:
- `step_waitlist_stays_off_test.go`: whom the owner took off stays off (each state of the step, each way off, each way back; and before each query of a
  later try); those given back together are on the list in their order, their confirmations one after another.
- `hosted_step_waitlist_test.go`: the same on the service, with the night. `internal/hosted/step_waitlist_test.go`: the night counts as sent what went out.
- `step_waitlist_test.go`: the line is called "On the waitlist".

Green, and to stay so: `step_doers_guard_test.go` (both guards: one finds a part that is not given, the other lets each kind run at once and later in
both places, and finds one that is given as nil), a step that was given another list between two tries, and the removal just while the first try is at it.
- (default) A list that is deleted and made again under its id keeps out who was on it, for the runs of then. Its line is open but for "done".
- There is no way to take several people off at once, and no tool of an agent that takes one off: the table has the button and the deleted list.
- (default) "Try again" may still stand at a step whose person was taken off: pressed, it ends as "Removed from the list".

## What was run
By name: the tests above, and the lists they belong to. Not run: whole packages, the whole root, the rest of the browser specs.
