# T32 build: third hand-off

Commits: bc803e57 (refused address), b7c4d941 (old methods out), 3ec56904
(program-wide checks), adef8c5d (the note of a step holds no organization open), and the
bound on how many organizations have their steps begun at once.

Answers:
- TestRoomThatComes... hung by the test: its `once.Do` sleeps inside synctest, the chat step waits
  on that mutex and the fake clock never moves. No run waits for a place its own turn holds.
- TestWhyAnEmailIsLeftOut: done. Break `plans` after `f.starts`, and all four pass.
- "a message after Not spam": left out when the month is used up (ACT-R7); expect "left_out".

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

Red on the base: TestWhatStripeTakesLong..., TestWhatIsNotedComesOverABiggerPlan,
TestWhatWasThereBefore...
NOT MET (brief step 3): TestSlow_ThreeThousandOrganizationsAreAskedAtOnce passes where it ends within
a minute, and fails under load: the notes come due, and rounds open organizations with nothing waiting
in places for work behind (1011 and 1018 databases, want 1000). Taking a note away races a message
that is noted and not yet written (background.go stepsToDo, limits.go StepsDue). Lead decides.

Give a compiled test binary GOTOOLCHAIN, or tests that call `go` take the one on PATH.
