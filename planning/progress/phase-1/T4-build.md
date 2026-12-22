# T4 · build

Commits: two, neither changes behaviour. `Split the store and the handlers by subject` moves code and adds the two
names to `sensitive=`; this note is in the second. `T4-same.go` exits 0 (239 and 386 pieces, none differ).

## internal/store
- `store.go`: the `Store` type, `ErrNotFound`, `sqliteTimestamp`, opening, reopening and closing.
- `schema.go`: the schema and the three migration passes, with `execQuerier`.
- `users.go`: users and their passwords.
- `sessions.go`: sessions, with `hashToken` and `newSecret`.
- `forms.go`: forms.
- `submissions.go`: accepted submissions, the read filter and `decodeSubmissionData`.
- `waitlists.go`: waitlists and their entries.
- `broadcasts.go`: broadcasts and their deliveries.

## internal/handler
- `admin.go`: what both halves share (`AdminStore`, `AdminHandler`), `FlashData`, `Success`.
- `forms.go`: the dashboard, creating, editing and deleting a form, testing its webhook.
- `submissions.go`: a form's list of messages, one message, read, delete, CSV export.

## Choices
- `sqliteTimestamp` in `store.go`: every subject that writes a time uses it.
- `hashToken`, `newSecret` in `sessions.go`, where they stood: API tokens and OAuth use them too.
- `decodeSubmissionData` in `submissions.go`: quarantine reads it too.
- `QuarantinedSince` with `Submission`, not in `quarantine.go`: it stays with its type.
- `FormDetail` in `submissions.go`: the page is the list of messages; `pageSize` stayed beside it.
- `TestWebhook` in `forms.go`: it tests a form's settings.
- `admin.go` is kept: the handler type belongs to neither half, `newFlash` serves other pages too, and
  `Success` is the visitor's page.

## Left as they were
- `internal/store/users.go:104` says "the seed below"; the seed is in `store.go` (`New`).
- `internal/handler/quarantine_submit_test.go:435` names `store.go` for what is now `submissions.go`.
- `internal/backup/restore_test.go:502` quotes `store.go` line numbers from a past race.
- `AGENTS.md` and the guides name no moved file. The dated specs in `docs/design/specs/` do; they record
  what was planned at the time, so they are unchanged.
- At the merge with T5: a new file in `internal/handler` must be in `sensitive=` or `normallyReviewed`.
