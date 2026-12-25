# T28 · build stage

Commits: the file (`takeout`), the role (`TakeAll`), the table `exports`, then what runs behind it, the email and the pages.

## Red, and why: four guards of the root package want a line each in their lists

Not changed: the brief says no test is changed. Each is for the test author.

| Test | Line it wants |
|---|---|
| `layout_test.go:236` ofTheService | `internal/takeout`: it reads members of the main database, and the takeout tests give it `*service.Main` |
| `own_file_test.go:56` allowed | `internal/hosted/export.go Open` (a ready zip), `write` (the zip being made), `syncFolder` (the folder) |
| `question_test.go:17` needNoQuestion | `"/admin/organization/data"`: asks for a file; the old one stays until the new one is whole. A dialog would stop `e2e/export.spec.ts` |
| `hosted_addresses_test.go:448` may | `internal/hosted/export.go tell`: by ids; `Accounts.mail` takes the addresses out |

One test list was changed (commit 1b943321): `internal/service/failing_test.go` asks the new methods of the main database.

## Left for the screen-builder

Widths, light and dark, `e2e/export.spec.ts`; the export states in `e2e/support/service-pages.ts`, `org.export` out of `notHere`.

## Decisions

- The pages are `templates/organization.html` with `.Export` set, so there is no new template: `organizations.go` Data, Prepare, File.
- Read faults: `internal/takeout/takeout.go` keeps the error of the row iterators (`failed`), `dbconn.Each` checks `rows.Err` and Close.
- Disk full: `internal/hosted/export.go` `write` (TakeOut, Sync, Close joined), rename, `syncFolder`. No test fills a disk.
- Room asked for before making: the database's size and 100 MB.
- A failure that cannot be noted is held in memory (`lost`) and noted at the next Prepare.
- A file is kept through the end of the seventh day after the day it was made; a failed row goes after seven days.
- The one CSV writer, the guard of a cell and `Columns` are `internal/sheet`; `RuleLabel` is in `screen`. `takeout` imports no `handler`.
- Names are told apart as macOS compares them (`takeout/same.go`), by a table made of Unicode data (`folds.txt`): the standard library has none, and x/text would be a new library.

## Screens

- States on `support/service-pages.ts`: ready to ask, being made, ready, ready while a new one is made, failed, failed with the old file there, after the last day (reached by the old link), an admin of two owners. `org.export` is out of `notHere`.
- "Prepare a new one" is a quiet button before "Download", which keeps the drawn place at the end. From 390 wide they stand side by side under the file; at 320 one over the other, both at the right. It is not there while one is made, nor after a failure, where "Try again" is.
- The file is the part `person` with a new value `Icon` in the place of the initial. Three rules in `hosted.css`: the file's name in bold, what follows it at the end of its line, 12 px between a card's text and a notice or line of that kind.
- Taken from the drawings: the hourglass while it is made, the owners in bold.
- A long file name pushed the page sideways on a phone; it wraps now.
- The text says "waitlist and rule" where the drawing has "rule and tag", as the tests stage chose.

## Red, for the test author

The browser lists have no line for the two new addresses, and the brief allows no change to them.

| Test | What it wants |
|---|---|
| `pages.spec.ts` T2-AC3, `no-script.spec.ts` GRD-AC35 | in `support/hosted.ts`, a group of its own spread into `onlyOnTheService`: `ofExport = { pages: ['/admin/organization/data', '/admin/organization/data/file'], posts: ['/admin/organization/data'] }`, and both addresses in `answers` of `every-service-page.spec.ts` as `['organization.html']`. Tried: green. Not in `ofOrganizations`: its walk would have to come to them |
| `organizations.spec.ts` "the whole way through" | it must see every sentence of `organization.html`, the Data tab's and the admin's line too: the walk has to go there |
