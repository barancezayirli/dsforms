# T3 · tests stage

The commit with `Tests: T3`. New: `internal/service` (types whole, functions are stubs), its 9 test files, `internal/cli/hosted_test.go`, `hosted_commands_test.go`.
Red: `tdd.sh red -- go test ./internal/service`, the same for `./internal/cli`; each test alone with `-run 'Name$'` (the first panic stops the rest).
A rough build in a throwaway copy passed all of it, 9 runs with `-race`; about 90 lines of it broken on purpose were each seen, but for five that change nothing.

| Item | Tests (`internal/service` unless named) |
|---|---|
| AC2 | `accounts_test.go`: the terms, one email in any capitals; `together_test.go`: signed up at once |
| AC13 | `TestTheLastOwnerStays`, `TestTheDatabaseItselfKeepsTheRules`, `TestTwoOwnersAtTheSameMoment`, `TestWhateverHappens…` (250 random steps), `failing_test.go` (dies halfway) |
| AC14 | `TestWhatEndsWithAPerson`, `TestInvitesEndWith…`, `TestNothingIsLeftOf…` |
| AC16 | `plans_test.go`; `cli/hosted_test.go`; `TestAServiceIsNotOpen…`; the built program |
| AC17 | `TestAnExceptionIsFor…`, `TestWhatIsBrokenInTheData…`; `layout_test.go`: the reason is read by commands alone |
| AC29 | `open_test.go`, `TestAThief…`, `TestTwoOrganizationsCanHaveOneName`, `TestAnAddressLeads…`; `layout_test.go`: the service stands apart; cli: unknown words on an install |
| AC35, D11 | `TestOneOrganizationOnTheFirstPlan`, `TestTwoOrganizationsAreMade…` |
| E15 | `failing_test.go`: every method, a new one too, is asked with each query refused |

Green from the start: the list of methods is whole, the reason is read by commands alone, an install's half of the command tests. Each was seen red with a break.

## For the builder

- `For(org)` gives an `*access.Accounts`, so that T5 can put it in the place of `Store.Accounts`. `access` has to write the organization of a token, a code and a grant, on the main database alone: `schema-*.txt` holds an install's tables. Carry `Work` along.
- "The database's own" is tested by statements through `DB()`: triggers and unique indexes, not code. An organization's rule on the first plan is one for a row made and one for a plan changed.
- Read nothing after the write: an account made, and an error since the answer could not be read back, is a finding of `TestAWriteThatTheMainDatabaseRefuses…`.
- Look at the file before opening it, as `store/kinds.go` does: share it rather than a second copy. Its number is not `workID`.
- `sensitive=` in `workflow.conf` gets `service`; `AGENTS.md` §3, §5 the package, and `service` in "All SQL lives in".
- `plan` says "held days", a command `held-days`. A plan is set as `setting=value`: name forms users messages held-days notices waitlist-mail agents, `first=yes`; an exception has also `until=2030-12-31` and `why=`; `org extra <id> none` ends it.
- `plan list`: id, forms, users, messages, held days, notices, waitlist mail, agents, first, organizations, name.

## For later tasks

- T5: `For(org).ListUsers()` still gives everybody of the service. The organization used last is not kept yet.
- T7: whether an address is verified is not kept yet; a link's use and what it does need one write, so `UseLink` grows there.
- T9, T10: `CreateInvite`, `Join` and `AddAddress` ask no limit yet; that has to be in the same write.
- T10: `Usage.Held` is the tally's `Held` as it was copied. T14: for which limit an email went out is not kept yet.
- T10, T15: that no word of a visitor gets in is held here by the list of tables alone; search the file once messages come.
