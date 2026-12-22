# T3 · decisions

Lead, 2026-12-21, on the test author's questions (all as the author proposed):
- The help says `formward <command>` now, although the image's program is `dsforms` until T6: both ship together.
- The wordmark changes now and gets its new look in T5.
- A refusal's realm is `formward`, the short name for programs; the name people see is `Formward`.
- A backup from the page is `formward-backup-<day>.db`; one made by command keeps its old start (D13).
- `internal/oldname` counts as tooling, like `internal/astcheck`.
- The pictures in docs/screenshots show the old name until they are retaken with the new look, before the phase's end.

## Review (Opus, 681926a..791b465): two suggestions, both taken (lead, 2026-12-21)
- A1: the daily summary's subject and the page's download name changed too, and no plan told the owner of an install → in T12's case for the upgrade guide, and in the build note
- A2: AGENTS.md said the binary keeps the old name, but `make build` writes the new one → corrected
- The test check put the old data file's names back into the sweep tests and the Backups page test (7827bf1)
- A consent screen left open across the upgrade is refused once: accepted, everyone signs in once more anyway (D5)
