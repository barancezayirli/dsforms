# T4 · decisions

Lead, 2026-12-21:
- A new file in internal/handler must be named as strictly reviewed or not (`sensitive=`, or the short list in `layout_test.go`); when T5 adds one, the merge does it (the test author's pick).

## Review (Opus, 6a81f8c..9351710): both findings accepted (lead, 2026-12-21)
- T4-1: `digest.go` sends an email that holds text a stranger typed, and was not strictly reviewed (before T4 either) → it is now
- T4-2: the length and review checks read one folder only → subfolders too
- Outside the range: `internal/letter` joins `sensitive=` when T10 makes it (in T10's Touches). `search.go` and `overview.go` read across all forms; phase 2's plan decides on their review once there are organizations.
- Three comments that name the old place are corrected in the next change to those files.
- `templatefuncs.go` stays with the normal review (the test author's pick): it computes values that the templates escape
- Fixed in 86117df (tests) and the commit after it (`digest` in `sensitive=`)
