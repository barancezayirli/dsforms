# T34: the tests, before the build

Commits with `Tests: T34`: d9e94e8a (store, driver), 7d18260c (pages, service, older tests), 9d064f0d and the last one (browser).
All are red at a stub, a missing page or a missing route. A rough build in a throwaway copy made the Go tests green; 18 faults put in it were all caught.
In the browser it was green but for its looks at 390 and 320 px (narrow text, small links): `every-page.spec.ts` is not proven green for "a new action, its kinds",
"a new action, with a page in the list", "form after a submit, several" and "ten with one off and one failing".

## Stubs to build
`internal/store/steps.go` (`ErrStepsFull`, `ErrStepTwice`), `internal/handler/form_steps.go` (`KindPage`, `StepPage`).

## Where the tests are
- Rules and limits: `internal/store/steps_rules_test.go`. A page for each kind: `internal/handler/try_chat_test.go` (run it alone, its stub ends the package). Pages: `form_steps*_test.go`, one driver `form_steps_driver_test.go`. Service: `hosted_form_steps_test.go`, `hosted_webhook_test.go`.
- Browser: `e2e/steps.spec.ts` (1280 and 390, with and without a script, install and service), and the lists `support/{pages,actions,today}.ts`.

## What a build has to answer to (default)
- `GET /admin/forms/{id}/after` is the list and takes no post. `GET /after/new`; `GET` and `POST /after/new/{kind}` (an unknown or later kind is 404); `GET` and `POST /after/{step}`.
- `POST /after/{step}/on` with `on`=true|false, the state that is wanted; `/move` with `do`=up|down, from the list as it is now; `/remove`, through the question that others use.
- Fields: `target`, `show`=own for a page of one's own. "Send a test" is `do`=test on the form that saves: it saves nothing and keeps what was typed (`data-unsaved="changed"`).
- A row is `li.step`; the switch a button with `role="switch"` and `aria-checked`; "Move up …" and "Move down …" have a name of their own in each row. The spec looks for `[data-sorted-handle]`.
- Dragging saves at once, by the routes above or its own; when that fails the page says so or shows the saved order.
- Templates: `form_step_new.html`, `form_step.html`; the list stays in `form_edit.html`.

## Lists that the build meets
- `internal/handler/name_test.go`: data for the new templates. `hosted_addresses_test.go:397`: the entry of `TestWebhook` goes. `question_test.go`: its keys.
- `install_questions_test.go`: 8 for the list, 7 for the others. `internal/webhook/guard_test.go` stays: the sentence of `Send` is not changed, the number comes another way.
- Gone: `SaveAfterSubmit`, the post to `/after`, `/test-webhook`, and `data-test-webhook` in `static/question.js`.
- `support/pages.ts` wants a state for each sentence of a template, also for a list that can't be read.
- T36 and T37 widen `theKinds` and `theStepPages`. T40 and T43 meet T34 in `log_ids_test.go`, `hosted_apart_test.go` and `support/pages.ts`.

## Not drawn, for the owner
1. The buttons and the handle that move a step, and what a drop says that could not be saved. 2. The question before "Remove", and "Remove" for a page.
3. "This action is no longer there". 4. Ten steps, and the look of "Already in the list". 5. "Not saved yet" beside a test.
6. A test email that worked, failed or has no mail server; too many tests; an address that nobody confirmed. 7. A failing notice for kinds other than Twenty.
8. Slack's page, and the titles of Discord and a webhook in the list. 9. A list that can't be read. 10. The errors of an address: empty, no server, inside.

## Not tested
A redirect on the service as a number; whether a run that was left out changes "failing"; whether "Our thank-you page" stays as a step. No whole suite was run.
