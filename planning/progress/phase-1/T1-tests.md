# T1 · tests stage

Commit: the one with `Tests: T1` on `phase-1/t1-fast-tests`. No stubs, no skips.

## Tests

| Criterion | Test | Now |
|---|---|---|
| T1-AC1 | `TestAPasswordIsCheapToHashInsideAGoTest`, `internal/store/store_test.go` | red: strength 12, want 4, on all three paths |
| T1-AC2 | `TestTheReleasedProgramStoresEveryPasswordAtStrength12`, `password_strength_test.go` | green, holds today |
| T1-AC3 | `TestAPasswordStoredByVersion130StillSignsIn`, `internal/handler/auth_test.go` | green, holds today |

- The AC2 test builds with the Dockerfile's own `go build` line (`releaseBuild`). If that line changes shape, it fails and says so. T1-AC2 holds only while this test is in the root package, which has the Dockerfile and `main.go`.
- The second AC2 case runs the program from a file named `formward.test`, with made-up settings. A check on the program's name or on a setting fails it; `testing.Testing()` does not.
- The hashes in the AC3 test were stored by a build of tag v1.3.0: `user add`, and its seeded admin.

## For the builder

- Make it green: `go test -race -count=1 ./internal/store -run 'TestAPasswordIsCheapToHashInsideAGoTest$'`. Replace the literal 12 at `internal/store/store.go:569`, `:752` and `:772` with `passwordCost()`.
- Set `slow_limit=10`. With cheap hashing, no test ran over 10 s here.

## Proven to fail, in a scratch clone with cheap hashing added

- AC2: the least strength everywhere; a `BCRYPT_COST` setting; a check for a `.test` file name; each of the three paths alone at 4.
- AC3: the hash rewritten at sign-in; the minimum length applied at sign-in; any password accepted.
- `TestClearHeldIsAtomicUnderConcurrentWrites`: `ClearHeld` with no transaction, 36 of 36 runs red (12 each on 1, 2 and 16 cores).

## The unsteady test

`TestClearHeldIsAtomicUnderConcurrentWrites` (`internal/store/quarantine_test.go`). Each writer now waits for a clearer to look after every 20 rows, and goes on past its 100 rows until a writer got between a look and a clear. Only a refusal with more rows than expected counts as overlap: before, one clearer refusing the other counted too. The pass on a single core without overlap is gone. The old total, exactly 200 rows, became "written equals deleted, and at least 200".

## The restore tests

Fixed: `TestImportRefusesWhenTheWALCannotBeFullyFlushed` waited out SQLite's 5 s busy timeout while the other restore tests queued behind it. Its live store now waits 100 ms. With cheap hashing it takes 0.8 s instead of 5.9, and the slowest test of `internal/backup` 3.7 s instead of 9.1. It is still red without the frames check in `Import`.
