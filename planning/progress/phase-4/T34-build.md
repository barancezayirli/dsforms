# T34 build

Commits: 013de350 (the steps), then the guard-test fixes and this note.

## Passes
- The T34 tests of the root package, internal/handler and internal/store; vet; fmt-check.
- Browser: steps, forms, settings, question; every-page "form after a submit" (4); every-service-page (41, run alone).

## Red until a list in a test has an entry (no test was changed)
Each was tried with the entries in a throwaway copy, and passed; the originals were put back.
- look_test.go:28 `templateParts`: "step", "step-kind".
- internal/store/failing_test.go (writes, near :256): Failing, RetargetStep, ShiftStep, SwitchOnStep, SwitchOffStep.
- internal/handler/name_test.go `standalonePageData`: form_step.html, form_step_new.html.
- hosted_addresses_test.go:397: take out "internal/handler/forms.go TestWebhook"; add
  "internal/handler/form_step_edit.go tryMail" (a mail error can hold the address).
- e2e/support/pages.ts, form_edit.html: a state saying "The actions can't be read right now. Try again."

## Red and not from this task
- hosted_addresses: internal/hosted/background.go beginSteps (the known one).

## Seen once, not explained
every-service-page run together with the other specs: signup, login, reset and account_state said the shared
app's `runs` had changed. All 41 pass when the spec runs alone.

## Decisions
- Undrawn words are all in internal/handler/form_step_words.go.
- "Our thank-you page" is a page step with an empty target; every saved step offers Remove.
- A test of an address refuses at the field only what is inside by itself. Where a name leads, the call judges,
  and its sentence says no more than "could not be reached" (hosted.go `judgeBy`).
- store.SaveAfterSubmit is kept: tests use it.
- No `connection` part: nothing here uses one; T36 can add it.
- A step row's styles are under `.steps-flow` (static/settings.css): pages.css already has `.step`.
- Sorting is static/sorted.js; the up and down buttons work without a script.
- Phone rows wrap: the drawings have the switch alone, and the move buttons and handle are extras.

## Not run
The whole root package, internal/hosted beyond its step and failed-run tests, -race, the other browser specs,
long tests. No test was written by this build.
