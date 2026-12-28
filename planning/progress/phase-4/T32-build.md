# T32 build: third hand-off

Commits: 9929e446 and 4c498535 (notes, below), bc803e57 (refused address), b7c4d941, 3ec56904
(program-wide checks), adef8c5d (the note of a step holds no organization open), and the
bound on how many organizations have their steps begun at once.

Fix round (bc895803..6bfd2548): the first look's A1 to A8. Second round (d55a5a00..0bd66998):
a message that ends counts too; a run that is Done is written however the write fails; no note
of steps where `ReleaseWaiting` lets in nobody (`Allowance.Around`); an owed, never tried
confirmation counts in `store.NextRun`, so the steps note welcomes after a kill or stop. That
reads the sign-ups with no index (the store tests fix the set of indexes), as OwedEntries does.
One held back because the plan or count can't be read is tried each round until it can be.

No test yet (webhook/steps.go Do): a refused address is `Refused` in the words of
`reach.ErrRefused`; a name that can't be looked up is tried again.

Faults of tests, for a test author (ways through tried in this stage or the last):
- root stop_test.go TestAStopDoesNotWaitForEver: wants the email not sent again; E5 sends it.
- hosted TestWhyAnEmailIsLeftOut; mail_noted TestWhatIsLeftOutIsNotedWhileAnotherWrites: above.
- hosted TestMoreEmails...: add `AND claimed_until = ''` in `kept`; TestTheOldest...: the same, `r.`.
- hosted TestTheRoundLetsInBeforeItDeletes: m-x0..2 need `wasTold`.
- hosted TestANoticeThatNeverArrives...: `\b2\b` also matches "organizations 2".
- hosted TestTenAtOnce...: `wasTold` writes through the raw handle and deadlocks with the turn;
  write by `dbconn.Queued(s.DB())`.
- root TestAPostLeadsTo...: `setTo` sets the old column; set the page step too.
- root TestAFormWritesTo...: `is` reads the old column, `has` sets the step only.
- root TestWhatAPersonCannotSee...: wait for `d.work` before `before := written()`.

Only the changed tests are run here; the whole suites run at the merge.
Red on the base: TestWhatStripeTakesLong..., TestWhatIsNotedComesOverABiggerPlan,
TestWhatWasThereBefore...
Notes of steps (9929e446, 4c498535): one is taken by whoever ends last, under a count of what is
coming, a message or a write of the note (hosted/background.go stepsOver). Numbers are random:
`1, note+1` came round again after a delete. mail_due has no such gap. The CLI notes nothing.
- hosted_crowd_test.go aDatabaseToCopy, a fault of the test: its six messages are never told of,
  so their emails are truly due, and rounds send them in the places of work behind, beyond Most.
  Three side by side all fail; all pass with `DELETE FROM runs` in that template.

Give a compiled test binary GOTOOLCHAIN, or tests that call `go` take the one on PATH.
