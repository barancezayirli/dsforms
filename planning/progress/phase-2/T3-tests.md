# T3 · tests stage

The commit with `Tests: T3`. New: `internal/service` (types whole, functions are stubs), its 9 test files, `internal/cli/hosted_test.go`, `hosted_commands_test.go`.

| Item | Tests (`internal/service` unless named) |
|---|---|
| AC2 | `accounts_test.go`: the terms, one email in any capitals; `together_test.go`: signed up at once |
| AC13 | `TestTheLastOwnerStays`, `TestTheDatabaseItselfKeepsTheRules`, `TestTwoOwnersAtTheSameMoment`, `TestWhateverHappens…` (250 random steps), `failing_test.go` (dies halfway) |
| AC14 | `TestWhatEndsWithAPerson`, `TestInvitesEndWith…`, `TestNothingIsLeftOf…` |
| AC16 | `plans_test.go`; `TestOnlyOnePlanCanBeTheFirst` (by raw SQL); `cli/hosted_test.go`; `TestAServiceIsNotOpen…`; the built program |
| AC17 | `TestAnExceptionIsFor…`, `TestWhatIsBrokenInTheData…`; `layout_test.go`: the reason is read by commands alone |
| AC29 | `open_test.go`, `TestAThief…`, `TestTwoOrganizationsCanHaveOneName`, `TestAnAddressLeads…`; `layout_test.go`: the service stands apart; cli: unknown words on an install, and `user`, `token`, `backup` refused on the hosted service |
| AC35, D11 | `TestOneOrganizationOnTheFirstPlan`, `TestANewFirstPlanGivesNobodyASecond…`, `TestTwoOrganizationsAreMade…` |
| E15 | `failing_test.go`: every method, a new one too, is asked with each query refused |

- One free organization a person (D11): it counts if it is on the first plan, or was made there and got no other plan since, whichever is first now. The row has to keep that. It counts for whoever made it, also after they handed it on and left, never for the new owner. The plan it has already is no other plan. Once organizations can be deleted (phase 3), a deleted one counts no more.

## The fix round (`Tests: T3`, after the build)

- Tests: L1 `TestOnlyItsOwnerReads…`, `TestWhoReadsANewDataFile` (store), the built program; L2 `…SaysEverySettingThatIsLeftOut` (plan, cli); L3, I1 `emails_test.go`; M1 `TestNobodyComesBackBy…`; M2 `TestAnAdminNeither…`, `TestAnOwnerAndAnAdminInvite…`, the random steps; M3 `TestACorrectedRule…`, `TestAStartThatCanNotPut…`; M4, M5 `rules_test.go`, which goes through the triggers there are.
- An owner's invite is one whose sender is an owner now. Once its time is over (`until`, against the new `sent_at`) it is none.
- What is no email is `ErrNotAnEmail` to who makes something with it, `ErrNotFound` to a lookup, `ErrWrongPassword` to a sign-in: `Main` needs its own `GetUserByUsername`, `CheckPassword` and `DeleteUser`. `For(org)` still has those of `access`: sign in on `m`.
- A mailbox with a blank before the "@", in quotes or not, is refused: the database takes none.
- `Addresses(org)` gives when each was added (a new column), so that the nightly round leaves one that is being made.
- `own_file_test.go` lists by name the functions that open a file: a function beside `dbconn.Create` goes in there.
- The two spellings of a domain (münchen, xn--mnchen-3ya) have no test: nothing in the module reads them.

## For later tasks

- T11, T13: `user`, `token` and `backup` get what they do on the hosted service; `TestTheCommandsOfAnInstallOnTheHostedService` and the built program's test change then.
- T5: `For(org).ListUsers()` still gives everybody of the service. The organization used last is not kept yet.
- T7: whether an address is verified is not kept yet; a link's use and what it does need one write, so `UseLink` grows there.
- T9, T10: `CreateInvite`, `Join` and `AddAddress` ask no limit yet; that has to be in the same write.
- T10: `Usage.Held` is the tally's `Held` as it was copied. T14: for which limit an email went out is not kept yet.
- T10, T15: that no word of a visitor gets in is held here by the list of tables alone; search the file once messages come.
