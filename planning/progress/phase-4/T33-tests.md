# T33: the tests, before the build

One commit with `Tests: T33`. Every new test is red at a stub, but `TestARedirectInsideIsRefusedAtThatStep`, `twentytest`'s own and the root ones:
the guard is really moved, so they are green, and were seen red with the guard, or the check, broken in a copy.

## Stubs to build
- `internal/reach/guard.go`: `Guard.Judge`. `Client` and all the rest is the moved code and works; `webhook` uses it already.
- `internal/twenty/twenty.go`: `Client`, `New`, `Check`, `Fields`, `Save`.

## Where the tests are
- ACT-AC17: `internal/twenty/person_test.go`, `company_test.go`, and the own fields in `told_test.go`.
- ACT-AC18: `cut_test.go`, `note_test.go`, `told_test.go` (keys, rights, too fast), `away_test.go` (strangers, 10 seconds, the key).
- ACT-AC49: `internal/reach/judge_test.go`, the end of `away_test.go`, and `TestWhoeverSendsAWebhookIsKnown` in `hosted_webhook_test.go`.
- `support_test.go` has the one driver. `twentytest` fails the test ("nobody tried") for each request that the source note doesn't cover.

## Decisions (defaults, to be overruled)
- `Guard.Open` is an install's; one that says nothing guards. `twenty.New` takes a guard and never an `http.Client`, so none can pass it by.
- Added beside the Interfaces: `ErrAway` ("Twenty did not answer"), `ErrNobody` ("Nobody to save"), `reach.ErrRefused`, `reach.ErrUnread`.
- A Twenty that is or leads inside ends as `reach.ErrRefused` and not as `ErrAway`, so that the run can fail at once.
- A save whose own time ends, or that the service cuts off, ends as `ErrAway`.
- A record that is gone (400 or 500) ends the same on both versions: as `ErrAway`, or as an error that is none of ours.
- `Judge`: an odd way to write a number is refused though no such name is found; an unknown name, or a lookup without an end, may be saved.
- `SlowDown.Until` is zero when no sensible time is named. `Saved.Refused` has the labels in the form's order, address first, at each try.
- What can't be sent stands below the text in the note, each with its label before it.
- An error has neither the key nor who wrote in it: the address of a request holds the visitor's, so `*url.Error` can't be handed on.
- `callsOut` sees `net`, `crypto/tls`, `net/smtp` and an opened guard too. Whoever may: `main.go`, `reach/guard.go`, `webhook.go`, `mail/smtp.go`.

## What the build should know
- Look for people and companies with `[ilike]` and `_` for the signs of the source note, then compare the whole address or name: lookalikes come too
  (tried since, on both versions; `lookalikes_test.go`).
- A key with characters lost or added at its end is 400 "Unknown token error." today and 401 on 1.17: lost on both.
- `pages_test.go` is the builder's. Accepted, and widened to the looks for people, living and deleted.
- After "duplicate", ask by the id: 404 is a colleague's delete, and nothing more is written.

## Left
- The builder: AGENTS.md §3 (`reach`, `twenty`).
- At the merge with T32: a webhook's run fails at once for `reach.ErrRefused`. That is its Doer's, and has no test here.
