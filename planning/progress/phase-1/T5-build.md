# T5 · build stage

Commits: `9b42acc` the build, `6bac220` the screens (planning/qa/phase-1/T5/).
Passes: `go test ./...`, `make e2e` (206). The gate: see the report.

## What the next agent needs

- Parts: templates/parts.html. `person`, `number`, `code`, `pager` and `page-head` are not called by a page yet; T7 on use them.
- No `tag-red` and no `tabs` rule: nothing uses them, and the guard refuses a rule nothing uses.
- static/app.css keeps `--a-500`, `--a-700`, `--a-800` for the charts in home.html and dashboard.html until T7.
- Unmoved pages got new class names, `data-label` on table cells (the phone list) and lost their tables' `min-width`.
- At 641-900 px the inbox table scrolls sideways inside its card, as before (T9).
- templates/broadcast_new.html says "recipient count unavailable" on a plain GET: `BroadcastPage`
  (internal/handler/waitlist_admin.go:424) never sets `RecipientCountKnown`. Old, and another task's file.
- A confirmation is asked on `submit` (static/app.js), so a button joined to a form by `form=` is asked too.

## Screens

`auth.signin.*`, `shell.nav.*`, `error.pages.*`, `public.thanks-*`, `question-*`, `side-panel-*`, `unmoved-*`,
each light and dark. `shell.nav.11` was made by renaming a table in a throwaway database, and
`error.pages.3` by breaking a template in a throwaway build.

## Fix rounds

- The menu button is a link in base.html that static/app.js swaps for a button: two elements would be a hidden control.
- The old cookie names are auth.OldCookieName and flash.OldCookieName; only tests import internal/oldname.
- A menu opened by its link before app.js loaded is taken over by the script (adoptMenu).
- go test ./... and make e2e (242) pass; question_test.go found no form of today that neither asks nor is listed.
