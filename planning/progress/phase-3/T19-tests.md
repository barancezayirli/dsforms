# T19 · tests stage

The commits with `Tests: T19`. Red: `tdd.sh red -- go test <package> -run '^Name$'`, one test at a time (a stub ends the whole run). Gone over against a rough build that makes them green, and wrong ones of it.

| Item | Tests |
|---|---|
| AC17, E14: plan, extras, exception | `internal/plan/extras_test.go`, `internal/service/extras_test.go`; from then on: `internal/hosted/mail_count_test.go` |
| AC17, §3: `org exception`, `org extra`, the guide | `internal/cli/hosted_test.go`, `hosted_emails_test.go` |
| R17, AC18, D8, E16: the count | `internal/service/emails_used_test.go` |
| AC18, E15, E16: around each email, three ways at once, refused or not confirmed, killed, the turn of a month | `internal/hosted/mail_count_test.go`, `plan_mail_test.go` |
| AC19: an email to a waitlist stops and goes on | `internal/hosted/mail_stops_test.go`, `hosted_emails_test.go`, `internal/handler/limits_mail_test.go` |
| AC20: what the owners are told | `internal/hosted/mail_told_test.go` |
| AC22, and R17's guard over every way of sending | `hosted_emails_test.go` |
| R17, §2: a main database of phase 2 | `internal/service/phase2_test.go`, `testdata/phase-2.sql` |

## For the builder

- Stubs: `plan.Extra.Check`, `plan.Effective` with extras, `service.TakeEmail`, `GiveEmailBack`, `EmailsUsed`. `Emails` stands beside `Notices` and `WaitlistMail` in `plan.Plan` and `plan.Change`: take those two out, with their columns, settings and words. No test names them any more. `support.SwitchedOn` then has the agents alone.
- Tables, by name: `extras` (id, name, forms, users, messages, emails), `subscription_extras` (organization_id, extra, until: NULL goes on; one row for each of both), `emails_used` (organization_id, month, emails), and `emails` in `plans` and `exceptions`. `support.HasExtra` writes the first two, so a later column needs a default. The kinds in `limit_emails` are checked by its table: a database from before has to take the new ones.
- An extra that comes, ends or changes puts its organizations into `to_look_at`, whoever writes it.
- The order for one email: the plan, whom it may go to, the count, the mail server; given back where `handler.Unsure` says no. A way left out before the mail server counts nothing.
- What stops: a new message or a confirmation is left out for good (`ErrLeftOut`), one whose number can't be read is owed (`ErrHeldBack`), one to a waitlist waits with no try counted, keeps its note in `mail_due`, and leaves its place to others.
- `TakeEmail` and `GiveEmailBack` are called in one file of `internal/hosted`. The guard lists each file that hands over an email: a new one needs its reason there.
- The words that a page has only at such a moment go on the list `unseen` of `e2e/plan.spec.ts`.
- The browser tests are red until the switches are out of `plan.Change`: their folder is made with the number alone.

## My choices

- A plan without emails sends no link to an address outside (as decided in phase 2); with all used it goes out, uncounted. The case of AC22 reads as if it went out in both: a question to the owner.
- What an exception gives is marked "agreed" on the plan's page, never "extra": a question too, for the picture `plan.usage.exception` has the old word.
- An exception from before that names one switch: 1,000 if emails of a kind were left, else 0. One that names none: the plan's number.
- A refused email of a new message is not tried again, as today; its place is the next one's.
- An extra ends at the moment `until`. A sum stops at the greatest number. An extra below zero is an error.
- The owners are told right after the email that reaches it, and by the night if that was cut off; never of a month that is over. "2 emails left this month"; "The 10 emails of March are used", with "New messages still arrive in the inbox" and the day it starts again.
- With all used an email to a waitlist can be written, and waits; the page says so. With a number of 0 it is refused, as today.
- While all are used no page promises an email for what waits or is held.
- The plan's page says "80 emails a month". The row of what is used is T25's.
