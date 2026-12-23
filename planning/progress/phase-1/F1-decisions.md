# F1 · three older points from the reviews

Not one of the phase's 16 tasks: points that were there before, found while reviewing T1 and T4 (lead, 2026-12-21).

- Every CSV the app writes goes through `writeCSV` (`internal/handler/csv.go`), which writes each name and value as text: wherever a spreadsheet could begin a cell, a character that starts a formula gets a single quote in front of it. No exceptions but "-)", so a list in an exported message shows a quote too.
- A new password ends that person's sessions in the same transaction, on the page and by command.
- A sign-in try does the same work whether the username exists or not.
- The password page says that the password was changed when only the new session failed, and "Something went wrong" when the database can't check the old one.
- Reviewed twice (Opus); all findings fixed.
- After T5: the sign-in page shows "password was changed", and says so when the database fails.
