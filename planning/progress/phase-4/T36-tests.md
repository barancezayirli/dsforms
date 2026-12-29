# T36 tests: save the person in Twenty

Branch phase-4/t36-twenty: c4d40575 store · e46e0f20 connecting · 265a9639 fields, saving, lost, many, hosted, "See plans" · efe45bd5 the lists · the last one, the browser.

**What there is.** internal/store/connections_test.go · twenty_{connect,fields,saved,lost,many}_test.go, hosted_twenty_test.go (51 tests; drivers twenty_driver_test.go, twenty_hosted_driver_test.go) · e2e/twenty.spec.ts, with its states in e2e/support/pages.ts, its actions in actions.ts and a Twenty for a browser in e2e/support/twenty{.ts,/main.go}.
**Red** for want of the pages and the table: 404 of /admin/twenty, "Save in Twenty" not offered, `panic: todo`, no table `connections`. Red before T36 on this base, not ours: internal/hosted TestTheRoundNotesTheStepsOfManyAtOnce, TestTheLogOfANoticeThatFailsForAPage; no-script.spec.ts lacks send-link and sorted-* in actions.ts (sorted-* is in 8f3f207c).
**Proof.** All were green against a throwaway build and 17 of 18 wrong builds went red (the Go tests). The 18th is no fault: "does the step still ask" is looked at again after the wait for a turn.

**Stubs.** internal/store/connections.go:19-38, all `panic("todo")` · `StepTwenty` in internal/store/steps.go · `serverDeps.guard` in routes.go:49: main.go passes `reach.Guard{Open: true}`, which only the browser tests notice; the hosted service passes its own · twentytest `AddKey`, `RemoveField`, `SwitchField`, ownnet `ServeWith`: done, for tests alone.

**The table** is in internal/store/testdata/schema-new, letter for letter; it goes into `restored` (internal/store/replace.go:21), after "runs". A form has Twenty once: `room()`, as for a page.

**For the builder**
- One at a time and 60 a minute are for an address and a key, whoever asks: one object, made where the program starts and handed to all runners. No package variable. Waiting for it ends with ctx and uses up no try.
- A save has 2 minutes, a try 1 (`ownTime`, internal/steps/steps.go:96).
- A message without a text makes a contact without a note: internal/twenty/save.go leaves the note out when it is blank and nothing was refused.
- `client.Fields` gives fields of every type: offer TEXT and PHONES.
- `http://` is for an install alone.
- The key is a password field with autocomplete "new-password" (ORG-AC33). A select is 44 px high on a phone, and a wrong one says why beside a sign.
- The button for all that was missed is one write before anything waits. Whoever calls `TryMissed` needs a row in `waysIn` (internal/hosted/steps_notes_test.go:64).
- Lists that need the data of the two new pages: `pageMarkers` (internal/handler/templates_test.go:368), TestANoticeLooksAsWhatItSays (notice_test.go:24), `learnsOfALimit` (hosted_see_plans_guard_test.go:149). In the code: `stepLooks`, `kindIcons`, steps/told.go, the lists of log words and ids.

**Decisions (default)**
- GET, POST /admin/twenty, POST /admin/twenty/again, POST /admin/twenty/disconnect, for owner and admin. A hidden `form` says where connecting leads back to. Files twenty.html, form_step_twenty.html: other names change visit_test.go:677 and visitor_pages_test.go:569.
- Connecting from a form leads to what goes where ("Save"); connected already, it says "Save action".
- Once the key is lost, later messages stand as failed with no try used. "Try … again" is not shown while it is lost.
- A key is never shown again. "until" comes from the key itself. An export says "set"; a backup keeps the key (the guide has to say so).
- "Send a test" writes nothing in Twenty.

**Not drawn, and tested for what they say:** the question before disconnecting, a field gone from Twenty, one place chosen twice, a key without a right. The owner sees a picture of each.

**Where it meets others.** T37, T39, T41: `theKinds` (form_steps_driver_test.go:59), `theStepPages`, steps/told.go, `limitPlaces`, `callsOf`, the schema files, e2e/support/{pages,actions}.ts. To run e2e: `npm ci` in e2e, then `playwright test -g Twenty`. The double import of `steps` in actions.ts is taken over from afaa4244, the same letters.

**After the first look.** Nothing of an answer but a plain code, and what is kept of the turns: internal/twenty/told_test.go, turns_test.go · the same in the log, on the pages and to an agent, and connecting counted with the tests: hosted_twenty_test.go · how large the pages get: twenty_size_test.go. Chosen there (default): a page has 2 MB at the most, and no choice is longer than the name of a field, 200 signs; what is mapped stays however many fields Twenty has; a wrong address or an empty key is no try.

**After the review.** What is due beside a Twenty that hangs: internal/hosted/steps_twenty_test.go · the pause that Twenty asks for, and a message put off for a day: twenty_slow_test.go · a test without the plan: hosted_twenty_test.go · days of another year: twenty_connect_test.go · one field to one place once, and the bound of what is stored and of names that take more on a page: twenty_size_test.go. That some fields are left out is said at the choices, in the same file: the sentence of Twenty's own is the lead's, that of the form's has to say "more fields than fit" too. Chosen there (default): a page has 100 rows at the most, two for each field of a form; a repeated row is saved once and not refused; a message fails between 24 and 27 hours after it was put off first. Twenty does not count the question for its fields, so opening a step is never told "too many". A wait for our own line is not counted in the 24 hours: internal/hosted/steps_twenty_test.go.
