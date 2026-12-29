# T36 build, part 1 (beneath the pages)

Commits: 51f9d73f store · 637cf989 doer · de520946 merge T37 · 14e97489 export · 27823eed Doing · 26a594cc until.

Passes: whole `internal/store`, `twenty`, `steps`, `takeout`, `backup`; `internal/cli` and the step tests of
`internal/hosted` by name. Not run: e2e, a real Twenty through the runner.
With a throwaway driver (connect and add the step straight into the store), `twenty_saved_test.go`,
`twenty_many_test.go` and the missing right passed 10 runs of 10; no committed test reaches the doer yet.

## For part 2
- `routes.go:328` `turns`: the pages call Twenty with `turns.Client(address, key, now)` (paced, guarded).
- Connect: trim the key before `store.Connect`; `KeyUntil: twenty.Until(key)`; `Since: now`.
- A page that gets `twenty.ErrLost`: `LoseConnection(store.StepTwenty, key, twenty.KeyLost, now)` (E64 too).
- Mapping: `Step.Fields = store.MapTo(rows)`, in page order, no row for "Do not save". Type "" for
  `ToName`/`ToEmail`/`ToCompany`/`ToNote`; else To, Type, Label of `twenty.Field`. `AddStep`/`SaveStep` write it.
- Words: `twenty.KeyLost`, `twenty.NotConnected`. A second Twenty step is `store.ErrStepTwice`.
- "All again": `store.TryMissed`; needs its row in `waysIn` (`internal/hosted/steps_notes_test.go:64`).
- Plan: the runner leaves runs out by itself (`handler.Featured`); the pages ask `NotInPlan(r, plan.Twenty)`.

## Decisions
- Pacing: 10 calls at once, then 50 a minute, so no minute has more than 60, also just after a start.
- After "too many", nobody asks for 61 s at least, also where Twenty names 1 s.
- A run waits 30 s for the one before it, and not at all once a stop begins: put back, no try.
- No connection, or a lost one: failed without a try. "Try again" asks: `run.Tries > RunTries`.
  A run of "all again" that meets a key lost meanwhile therefore asks once too.
- A run that saved all says `steps.SaidSent`, which the line does not show.

## Red, and why
- Pages (part 2): `twenty_*`, `hosted_twenty_test.go`, e2e, `TestEachKindIsPickedAndAdded`,
  `TestWhatCanNotBeAddedIsNotOffered`, `TestEachKindOfAStepHasOnePage`.
- Test author: `e2e/support/twenty` is not in `forTests` (`layout_test.go:80`): two GRD-R2 tests.
- T37, red on its branch too: `root_guard` (`form_step_choices.go:46`), `TestEveryPromiseOfAnEmailIsKnown`,
  `TestEveryStoreInterfaceMethodIsCalled` (`ListWaitlists`; and about every other run `Doing.Waitlists`,
  because two structs hold `WaitlistStepStore` and the guard keeps whichever its map gives last).
