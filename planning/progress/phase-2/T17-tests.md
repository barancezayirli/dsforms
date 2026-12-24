# T17 · tests stage

The commits with `Tests: T17`. No stubs, no skips: all is seen from outside. Red: `tdd.sh red -- go test . -run '^Name$'`, and `make e2e E2E_ARGS="notify.spec.ts"`. Gone over once more against a rough build of the rule and 28 wrong ones.

| Item | Tests |
|---|---|
| AC36, R20: who is asked, and how an address is typed; nothing before the yes, nor after it for what came before; the link; the day's number, also at once and with a mail server that refuses; leaving; plan; what can't be read; copies; names; member and agent | `hosted_notify_test.go` |
| AC29: an install | the same file, `TestAnInstallWritesToWhomeverItIsTold` (red seen on a broken `emails` in `submit.go`) |
| AC36: by keyboard, without scripts | `e2e/notify.spec.ts` |
| AC36, AC33: each new state, its widths, colours and drawing | `e2e/support/service-pages.ts` |

## For the builder

- The table is `notice_addresses` in the main database (tests rename or look for it). Routes and method names are yours. The link's page is taken to be `account_state.html`.
- The day's number needs phase-2/fix-safe first: `welcomes`, ten a day with the confirmations, and three links from one organization. An email that surely was not sent counts for nothing, as there.
- What came before the yes is told by the message's `created_at`, to the second: it is the computer's clock, while the yes is dated by the service's (`Now`). A test that moves the clock looks at the page instead.
- Who is of the organization: members, and the `former_emails` of those who are members now. A leaver's rows stay in that table and don't count. Leaving ends the yes of each address they had there, and no other.
- Older tests write to made-up addresses: `support.HadBefore` (testdata/upgrade/support) makes each a former one of an owner. `hosted_background_test.go` looks at the forms now, since whoever is out gets no email before the round either.
- The link's life is the invite's (`inviteLife`): 7 days. `email_links` needs an account, so it can't hold these.
- Lists to add to (`Test change:`): the tables in `TestNothingInACopyLetsAnybodyIn` (a copy keeps the yes and no link) and in `internal/service/open_test.go`; the methods in `internal/service/failing_test.go`; the routes in `callsOf` (hosted_apart_test.go) and roles_routes_test.go; `needNoQuestion` (question_test.go); new words or routes in `service-pages.ts`. A copy is also made of a database that has no such table yet.

## My choices

- Before any link went, or after the mail server refused it, the page says "<address> gets no emails yet." without "We sent a link", and its button is "Send the link". After "Send the link again" it says "We sent a link to <address>.".
- After seven days the page says "Ask <organization> to send it again." A used or older link is only held to "This link is too old".
- A text that is not one address gets nothing. A name at the mail server itself, such as "postmaster", is a stranger's.

## Not pinned

- What the notice of saving says when the email goes after the answer and fails, as an invite's does. The settings have to be right afterwards.
- Whether saving again sends a new link while one waits, and whether confirmations count toward the three of one organization.
- The box over waiting messages, which promises the missed emails: it would be untrue for an address without a yes. Asked in the report.
- A tool that sets a form's address: there is none.
