# T17 · tests stage

The commits with `Tests: T17`. No stubs, no skips: all is seen from outside. Red: `tdd.sh red -- go test . -run '^Name$'`, and `make e2e E2E_ARGS="notify.spec.ts"`.

| Item | Tests |
|---|---|
| AC36, R20: who is asked; nothing before the yes; the link; the day's number; leaving; plan; E15; copies; names; member and agent | `hosted_notify_test.go` |
| AC29: an install | the same file, `TestAnInstallWritesToWhomeverItIsTold` (red seen on a broken `emails` in `submit.go`) |
| AC36: by keyboard, without scripts | `e2e/notify.spec.ts` |
| AC36, AC33: each new state, its widths, colours and drawing | `e2e/support/service-pages.ts`; `notHere` in `every-service-page.spec.ts` has no T17 lines |

## For the builder

- The table is `notice_addresses` in the main database (two tests rename or look for it). Routes and method names are yours.
- The words are in the tests. The link's page is taken to be `account_state.html`.
- The day's number needs phase-2/fix-safe first: `welcomes` in `internal/hosted`, ten a day, three of them from one organization.
- Fixtures write to made-up addresses. `hadBefore` (`hosted_visitors_test.go`, `internal/hosted/background_test.go`) makes each a former address of an owner, so the rule must count `former_emails` of members. Checked with a crude form of the rule: all older tests of `.` and `internal/hosted` pass.
- The link's life is the invite's (`inviteLife`, members.go): 7 days. `email_links` needs an account, so it can't hold these.
- You will have to add to two older tests (`Test change:`): the tables of `TestNothingInACopyLetsAnybodyIn` (a copy keeps the yes and no link) and the method lists of `internal/service/failing_test.go`. A new route or new words need a line in `service-pages.ts`.

## My choices

- Before any link went (a plan that had no emails, or a form filled by no save) the page says "<address> gets no emails yet." without "We sent a link", and its button is "Send the link".
- After seven days the page says "Ask <organization> to send it again." A used or older link is only held to "This link is too old": nothing of it need be kept.
- A used link pressed again from the same browser is answered 200, whatever it shows.

## Judged

`Test accepted:` for the lead's two changes, in 4242e05e.

## Not pinned

- A tool that sets a form's address: there is none.
- A refused confirmation that counted against the links' number: fix-safe's own tests hold the confirmations.
