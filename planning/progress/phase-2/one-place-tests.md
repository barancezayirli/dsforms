# Phase 2, one place for what exists twice: the tests

## Red until the build is there, and what has to move
In `one_place_test.go`, each a look through the whole program:
- `TestOneNumberOfTriesForEveryEmail`: `limitTries` in `internal/service/limit_emails.go` and `SendTries` in
  `internal/store/owed.go` become one, which both read. The tries of a sign-in (`handler/users.go`) are another thing.
- `TestTheRolesAreListedOnce`: `roles.All`, the owner first, read by `internal/hosted/members.go` (three lists) and
  `internal/service/members.go`. The CHECKs of the schema are not looked at.
- `TestAListGoesIntoAStatementAsOneValue`: `json_each` in `internal/access/formscope.go`, in `kinds.go`,
  `quarantine.go`, `replace.go` and `submissions.go` of `internal/store`, and in `internal/service/limit_emails.go`.
  `replace.go` and `limit_emails.go` were on nobody's list.
- `TestADayIsWrittenInOnePlace`: `limits_box.go` and `quarantine_actions.go` of `internal/handler`, `invites.go` (which
  does not say UTC) and `plan.go` of `internal/hosted`. The way with the year stands in the same file.

With 40,000 ids or forms, "too many SQL variables" today:
- `internal/store/long_lists_test.go`: `DeleteSubmissions`, every read with a `FormScope`, `DeleteHeld`, `ClearHeld`.
- `internal/service/limit_emails_test.go`: `TestALimitIsNotedForAsManyOwnersAsThereAre`.

## Green, and there to stay so
- `TestEachKindOfEmailIsTriedThreeTimes`: message, chat, sign-up and limit email. Invites and the links of an
  account are sent once. Seen to fail with another number in either place.
- `TestTheScriptKnowsTheSameBlanks`: `question.js` and `sender.IsBlank`, sign by sign. Seen to fail with one missing.
- `TestOneHelperOfTheTestsReachesBelowTheDriver`: `modernc.org/libc` in `internal/dbfail` alone, and that in tests alone.

## The tests' own copies
- Waiting: `support.Comes` for what has to come within the program. All give up after 20 seconds, less than the 30 a
  write waits for its turn; before, it was 5 to 30. Left apart: loops that do work again each time, `within` of the
  crowd (it looks at progress), and a wait on a channel.
- The first plan: `allOn` in the root, `AllOn` in `internal/hosted`. Two, as a shared one needs a package of its own.
- The broadcaster has one mailer, `post`.
- In the browser: `support/parts.ts` finds the parts of a page, `signsIn` types a sign-in, `support/until.ts` waits.

## After the build
- No test asks `service.AddressGone`, `access.APIToken.Expired`, `HasDefaultPassword`, `store.FormsTelling` or
  `mail.MockMailer` any more: with the five taken out of a copy, `go vet ./...` is clean.
- Their cases are held by `AddressLost`, `GetAPIToken` (`TestATokenEndsAtItsTime`), the user's own `IsDefaultPassword`
  and `FormsTellingAny`. The mailer that records is `mockMailer` in `internal/handler`; the three tests of it went.
- New, for what no test of its own package held: tries and what is under way at once (`internal/ratelimit`), names and
  letters (`internal/sender`), an organization's agents and waitlists (`internal/hosted`). Each was seen to fail.
- A guard that waits for a name of the program fails once nothing has it: `astcheck.Declared`, or a count of its own.
