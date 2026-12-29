# T39 · the test stage

Branch `phase-4/t39-embed`, from 61a8d2a7. Every case has a test. Commits: c6b8e762 (page), 9b16e175 (settings, one message, hosted, lists), 9010e4fb and 38d65015 (browser), 4f2e820b (corrected). All red for a missing address, column or word. No stubs: everything goes through HTTP, SQL or a browser.

## Where they are
- `ready_form_test.go` the page and `/embed.js`; `ready_settings_test.go` the section, the line, the choice of a new form; `ready_sent_test.go` one filled-in form is one message; `hosted_ready_test.go`; `ready_guide_test.go` what a site has to allow.
- `e2e/ready-form.spec.ts` the page itself, `e2e/ready.spec.ts` on another site, with `support/ready.ts` and `support/site.ts`. States in `support/pages.ts`.

A throwaway build (not kept) passed the new Go tests, both specs and the lists I ran by name; not run on it: the whole suites, `internal/handler`, `TestSlow_…`. 38 wrong builds were tried: 37 caught, after two weak tests were mended. The last, sending twice, is stopped by the button and by the key alike.

## What they fix for the build
- Section "Ready-made form" at `/admin/forms/{id}/ready`: `title`, `button`, `thanks`, `colours` = light, dark, visitor. Columns `forms.ready_title`, `ready_button`, `ready_thanks`, `ready_colours`, `submissions.sent_key`, empty after an upgrade.
- `public_form.html` for the form, closed (404) and can't be shown (500, 503; 429 when looked at too often). One hidden field, the key, whose name joins `fields.Own` (`internal/fields/check.go`).
- The same key with the same words at the same form is one message. Other words are another message.
- `start` = html or ready on a new form. How the next address reaches the frame is open.
- Colours are the tokens of `static/app.css`; `static/form.css` has none of its own, and the page uses `bare-start` and `field` (`look_test.go`).
- The 30 seconds need `setTimeout`: the clock of the browser tests does not reach `AbortSignal.timeout`.
- A forbidden frame shows nothing: the script hears `securitypolicyviolation`.

## The review (G1 to G3), red until the fix round
- G1: `ready-form.spec.ts`, "has of its own" (four traps) and "breaks in the page itself" (three). Nothing in `form.js` asks the form for anything by name. Playwright does so too, so the first is done with the keyboard.
- G2: `TestAKeyThatWasTakenOpensNoWayRoundTheCheck` in `ready_tries_test.go`. The row "a message whose answer was lost, and another" is green today and has to stay: a stored message that is tried again must not count either.
- G3: "comes into it" (six). Several new fields stand in the owner's order, and the first of them has the focus; the answer 422 has them in the order of the alphabet.

- Found by the guards: `TestEveryPageThatBreaksSaysSomethingWentWrong` (a broken `public_form.html` ends in a panic, since `icons()` takes the sprite for granted), and `every-page.spec.ts`, "a ready-made form that was not sent" (the notice has no sign; the drawing has none either, so the lead decides).

## Yours, not changed here
`internal/handler/templates_test.go:327` (the new template, a page for visitors), `testdata/schema-*.txt`, `look_test.go` `templateParts` and AGENTS.md if `ready-form` goes into `parts.html`.

## Defaults
- (default) Light until somebody picks. At most 200 letters. Any-field forms need all three fields.
- (default) A new form opens on Connect when nothing or something unknown was chosen. A post of an old page keeps its redirect and chat address, or is told why not.
- (default) An id that never was and a deleted one are the same page, byte for byte. `sent_key` is not in the takeout.

## Not drawn, the owner sees a picture
Can't be shown right now; too many tries, busy, too long; closed while typing; a field that came in while typing, now in the form; a number that is none.

## Decided after
The third message of one computer to a form is held (`CheckRepeatIP`). A try with the key and the words of one before counts once, also when that one failed with us: `ready_tries_test.go`. An install counts in `internal/screen/screen.go:328`, the service in `repeats.go:69`.

## Where others meet
`router.go:219` (`mountVisitors`), `routes.go:474`, `hosted.go:587`, `internal/handler/form_sections.go:35`, `forms.go:376` and the submit path with T34, T35, T40, T41; the lists `form_sections_test.go`, `visitor_pages_test.go`, `hosted_apart_test.go`, `question_test.go`, `e2e/support/pages.ts`, `today.ts`, and the column lists in `internal/cli/box_test.go`, `internal/store/schema_test.go`, `internal/takeout`.
`pages.spec.ts` said once, for tokens and waitlists, "runs: other contents": the program's own rounds reach the shared app. Green when repeated; not from T39.
