# T32 build: second hand-off (not finished)

Done and pushed: build steps 1 and 2 of the second brief; most of step 3 (internal/hosted).
Commits: 5464eb50 (stop, log names), 249880b3 (copies and export), 675dd062 (rounds).

Decisions made here:
- A stop leaves an email that was under way waiting, also where it may have arrived (E5).
- A round does one message per turn, steps one after another (`Runner.OneByOne`); the 10 s
  "beside" holds for a message that just arrived and for an install's look.
- A look (tried = 0) leaves a step that failed before to the note of the steps and the night.
- A message being let in is kept for Message/Messages (`Runner.Arriving`).

Green: steps, store, handler, mail, webhook, underway, service, cli, takeout; go vet, gofmt.
Of the hosted tests that failed, run by name, all but those below pass.

Red, faults of the tests as far as seen (not changed; a test author judges):
- root stop_test.go TestAStopDoesNotWaitForEver: wants the message's email not sent again; the
  stopped case of upgrade_steps_test.go wants it sent. E5 decides for sending.
- hosted steps_test.go TestWhyAnEmailIsLeftOut/plan can't be read: the start makes `plans`
  anew, so the rename back fails.
- mail_waits_test.go TestMoreEmails...: add `AND claimed_until = ''` to the query of `kept`;
  TestTheOldest...: `AND r.claimed_until = ''`. Both pass with that.
- round_test.go TestTheRoundLetsInBeforeItDeletes: m-x0..2 need `wasTold`. Passes with that.
- letting_in_test.go TestANoticeThatNeverArrivesIsGivenUp: `\b2\b` also matches
  "organizations 2" in every night's line.
- mail_noted_test.go ofEachKind "a message after Not spam": done is "done", but
  TestWhatIsLeftOutIsNotedWhileAnotherWrites leaves it out ("left_out").

Left, in this order:
1. The whole of internal/hosted in parts (only the once-red names and RoomThat... were run;
   TestEveryLineThatCanHoldAnAddress and the other root guards not run since).
2. TestSlow_ThreeThousandOrganizationsAreAskedAtOnce (brief step 4).
3. Take out OwedMessages, ClaimMessage, Unclaim, SendFailed, OweEmail, MarkNotified,
   MarkChatTold and the test parts that call only them (step 5); Claimed still asks the old
   columns of submissions.
4. Step 6: the 49 new tests, root package in parts, mcpserver, break-the-code check.
