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
- Gate at 2d6f255a: 2 to 6 ok, test-check waits for the test author; no test slow alone (load 77 to 114).
- T2-same 4bc36a6..HEAD: 1505 answers, 3 not the same, each /static/parts.css: the three width rules above. No page of an
  install differs: it asks neither "new token" nor "consent" with the "Which forms" mistake.
