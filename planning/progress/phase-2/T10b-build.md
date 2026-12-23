# T10, second half · build stage

Commits: `9b7398d` the build; then `CONTACT_EMAIL`, its test lists, a test for `text_hidden`, the pins.
The tests of `f5cff9b` are green, none edited. T2-same `4bc36a6`..HEAD: 1487 answers, 0 not the same.

## What later tasks call

- `handler.Limits` (`internal/handler/limits.go`): `Allowance`, `Counted`, `HeldDays`, `Make`, `Delete`. `NoLimits` for an install. Hosted: `internal/hosted.Limits`, made in `hosted.go` `ready`.
- `service.AddAddress` answers `*plan.FullError` for a form over the plan: a tool that makes one needs `Make` only.
- `config.Hosted.Contact` (`CONTACT_EMAIL`): nothing shows it yet. T12's "Ask us for more" does.
- `store.Allowance.Unread()`: "Not spam" then leaves the message held.

## Decisions

- The refusal of one form too many is the new-form page again, what was typed kept, with the sentence as a notice.
- The count is copied per month and whole, in the background of the organization; a failed copy comes with the next one of that month.
- Where the plan's days can't be read the quarantine names no number and says that something is missing.
- `internal/hosted` is new, so that `hosted.go` changes by little (T7 changes it too).

## Left

- T13: the night's release and sweeps, and addresses a crash or a failed write left without a form. Such an address counts toward the plan's forms until then.
- `text_hidden` is in `list_quarantine` alone; `get_submission` shows a hidden one with empty fields.

## Fix round, after the review (`dc61cbb`)

- How many wait has no reason and has the clock; a waitlist says it too. The panel promises "Not spam" only while `store.GoesIn` says it is so.
- "Not spam" says until when what waits is kept. The questions before a delete name who waits. A refused form says how many there are: the addresses that are not gone, so a half-done one counts.
- The number of held ones is of the plan's days; an install's is of 30 as before.
- `mcpserver.Options.SaysHidden`: the service alone has `text_hidden`. The sentence is `plan.HiddenWhy`, the same on the page.
- `icons_hosted.html` and `build-icons.sh` are from the accounts branch, with `ph-clock` added; `base.html` includes it on the service.
- `idx_addresses_live`, service only. T2-same `4bc36a6`..HEAD: 1505 answers, 0 not the same.
- Lists changed (`Tests: T10`): `failing_test.go`, and for the second sprite `look_test.go` and `e2e/pages.spec.ts`.
