# T16 build: what the tests of every page found

- Asking without a script: `internal/handler/question.go` (Question, AskData, Unasked), `templates/ask.html`. The
  forms hold `ask=first` (`data-ask`), which `static/question.js` leaves out after a yes. Who may is checked before
  the page is drawn and again by the write. A post without the field acts as before. Deleting is as it was.
- A new question: give the form `data-confirm` and the field, and have its handler answer `handler.Unasked` with ask.html.
- `breakable` is now in the parts `page-head`, `notice` and `empty`, and at invite, oauth_consent, plan, organization
  and the dialog (by the script). Without an "@" it gives the text back, so that nothing else changes. A truncated line
  is left as it is.
- Errors: role in members_invite, "Which forms" in access_fields, installs too.
- Members on a phone: Remove on a line of its own at the right, the choice 44 px (`static/hosted.css`).
- `docs/hosted.md` holds what needs `HOSTED_DIR`, moved from operations.md; development.md names it without a link,
  since a link would make it a guide of an install.
- The Go tests of the pages read `<wbr>` as nothing, as visit_test.go did already.
- Red at 8922ff4e, green on `every-service-page.spec.ts service-ways.spec.ts`; `hosted_asked_test.go` holds who is asked.
- Fix round: a request with `ask` never writes (`Organization.ask`); leaving where one is not is answered at the door
  (hosted.go) as leaving is; `page-head` takes `Whole`; a choice in a list fills its line on a phone (parts.css);
  `.field-beside` keeps a key and its value side by side (inbox.css).
- feature/phase-2 is merged, without conflicts. No gate here: the lead runs one for all that is merged.
- Red on the feature branch itself: `TestNothingWaitsOnATestsClockButItsHelper` (two `synctest.Wait()` in
  limit_again_test.go).
- After the merge: e2e of the three specs 76 passed; T2-same 4bc36a6..HEAD 1505 answers, 6 not the same, only
  /static/parts.css and /static/inbox.css (the width rules).
