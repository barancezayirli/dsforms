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

## After the review (T33-decisions.md): red until it is built
- A1, A2: `between_test.go`. A colleague writes before each request in turn. One moment is left out, since Twenty can't be told "only if it is empty": the write
  that follows a look at the person at once.
- A4 and the names of inside: `internal/reach/judge_test.go`, at a call and behind a redirect too. The standard library has nothing that reads the
  other signs but `net/http` itself, and there is no `x/net` or `x/text` in go.mod.
- A5: `pages_test.go`. `Saved.NoCompany` is added for "the run says so"; a save asks 20 times at most, all counted.
- A7, A8, A10: `bounds_test.go`. A8 counts all memory asked for: 100 MB at most, where to read 8 MB alone is 40 and the build took 200 to 475.
- A9: `told_test.go`. A key with a blank or a line break inside, or none at all, is lost.
- After b5e1a71e, still red: a name that we read stands twice in an answer (`bounds_test.go`, two tests). Green: the company in the note
  (`pages_test.go`), each sentence of a webhook's failure (`webhook/sentences_test.go`).

## Left
- At the merge with T32: a webhook's run fails at once for `reach.ErrRefused`. That is its Doer's, and has no test here.
