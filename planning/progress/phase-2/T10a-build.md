# T10, first half · build stage

Commits `04a9441`, `436d74f`. The tests of `1bf170e` are green, none edited. Gate: all 6 passed. Before that it stopped twice on `slow_limit` alone (TestTheQuarantineIsNeverFalse…, a little over 10s with the computer busy). Store coverage 92.1%.

## What the second half, T12, T13 and T14 call (`internal/store/waiting.go`)

- The Allowance: `NoLimit()` (an install, given where the program is made) or `Allow(now, messages, held, heldDays)`. The zero one takes nothing in and loses nothing.
- Coming in: `TakeSubmission` :173, `TakeHeldSubmission` :208, `TakeEntry` :266. By hand: `HoldByHand` :326, `ReleaseHeld` :366.
- Pages: `Waiting(scope)` :429, `Tally(month)` :167, `Submission.Hidden`.
- At night and after a plan changes: `ReleaseWaiting` :465 (sends nothing itself), `DropWaiting` :510, `DropHeld` :530, and `PurgeHeldOlderThan` for held ones without days of their own.

## Left

- `CreateSubmission`, `CreateHeldSubmission`, `CreateEntry` and `MarkSpam` call the new ones with `NoLimit()` themselves; `RestoreSubmission` knows no limit either. The second half moves their callers and removes all five.
- `ReleaseHeld` passes over what is not held; `GetHeldSubmission` says why. One with `Notified` has nothing left to send.
- The position a filled trap field is answered with comes from `CountEntries`, which leaves out who waits.
- T13: what a stop leaves unsent after a release is its own, a column for it too. It copies the tally of the month before as well: letting in counts there.

## Decisions

- What a read leaves out: `arrived` and `onList` in `waiting.go` (AGENTS.md §5).
- `store` imports `plan`, for `plan.Month` alone.
- `reasonsOf` and `inOrderOfWaiting` are constants: they read no Submission, which the guard on the column list can't tell from a statement written in place.
- No index added. The admin's count of sign-ups now reads the rows: about 0.3 ms for 10,000 and 4 ms for 100,000, measured in SQLite on the busy computer, against next to nothing before.
- A held one is hidden only while held: restored by an older program, it reads as any message. No test holds this.

## After the review

- A held message that can't be read counts on no filter rule, then or later, as one that waits.
- The oldest first holds within one second: messages before sign-ups, and of each the one stored first (`rowid`), in `inOrderOfWaiting` and `ReleaseHeld`. No test can see it in `ReleaseHeld`: SQLite answers there in the stored order anyway. `DropWaiting` and `DropHeld` take all that is over at once, so they have no order.
- AGENTS.md §5 names the two counts that take in what waits.
- For the second half: a sign-up that waits and is sent again hears "already", so whoever guesses an address learns no more than that. The answer to a robot in the trap counts those that wait too, so that it is the next position: `CountEntries` leaves them out, so this replaces what "Left" says of it.
