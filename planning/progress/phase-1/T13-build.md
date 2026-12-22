# T13 build: waitlists, people, tokens and backups

Branch `phase-1/t13-settings`, from 9934254. Screenshots: `planning/qa/phase-1/T13/`.

## Done

The stylesheet and script split by subject; GRD-AC27 and GRD-AC28 pages; a waitlist person is named by the
stored address (`internal/handler/waitlist_people.go`, `namePerson`; test `waitlist_person_test.go`); typed
text has its own direction. Options on shared parts: page-head CountIcon, CountBlue, Name; field Autofocus,
Strength, Max; person Tag; bare-start Wide; `card-actions-even`; `data-confirm-names`/`-named`.

## Not met: tests that disagree with another, or with their own data

- `internal/handler/templatefuncs_test.go:401` wants "minimum 12 characters"; the pictures and
  `users_page_test.go` want "At least 12 characters.".
- `e2e/support/today.ts` 'consent' wants "Let Assistant in?"; `e2e/support/seed.ts:105` names the app
  "Assistant <tag>".
- `e2e/support/today.ts` 'email to a waitlist' wants "Waiting 1", "Failed 0", "You can leave this page.";
  with no mail server the worker marks it failed at once (`internal/broadcaster/broadcaster.go:106`).
  `T13-tests.md` says it stays "sending"; it does not.

## Decided while building (to confirm)

- Users list: every row says "Can do everything", no "Owner" (no roles yet). The "Your account" card stays.
- Tokens: both empty states show when agents are connected by sign-in (`tokens_test.go` wants "No apps
  connected"). Dates of last use stay absolute. The column "Until" shows the end; there is no choice of it.
- Refused and failed restores keep today's sentences (`upgrade_restore_test.go`).
- The question's button keeps the name of the pressed button.

## Checks at 7e2b712

`go test`: only `TestRenderedPasswordHintStatesTheEnforcedMinimum` fails. `make e2e`: 446 passed, 3 failed: the two above
and the small link of "Sent before", fixed after that run (`settings.spec.ts` and `forms.spec.ts` then 59 passed).
Gate: 1-4 of 6 ok, stops at 5/6 on the same Go test; 6/6 not run. Log: scratchpad `T13-gate.out`.
