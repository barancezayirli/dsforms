# T41: the tests, before the build

Commits with `Tests: T41`: 5daebd51 (rules), 74e1c573 (store), 13c6803c (copies), e7d841c1 (pages), 6d932799 (service), a37eace5 (restore), 48a9a303 (lists), and this one (browser).
New tests are red at a stub or a missing page. A rough build in a throwaway copy made them green; it was no good look, so the looks are proven only as far as its pages go.

## Stubs to build
`internal/freebie/freebie.go`, `internal/store/freebies.go` (with `Allowance.WithoutFreebie`), `Submission.LandsElsewhere`, `serverDeps.room` (`routes.go`). Also `replace.go`, `whole.go`, `internal/takeout`.
Yours in older tests, since the shape is: data for `thanks.html` in `populatedPageDataAt` and `visitors` (`internal/handler/templates_test.go`), and `limitPlaces` for the two places that ask about the plan.

## Where the tests are
- ACT-AC32: `internal/freebie/`, `internal/store/freebies_test.go`, `freebie_page_test.go`. ACT-AC33: `freebie_thanks_test.go`. ACT-R16: `hosted_freebie_test.go`.
- ACT-AC39: `freebie_copies_test.go`, `internal/{cli,takeout,backup}`, `proxy_size_test.go`. Browser: `e2e/freebie.spec.ts`, and the lists in `e2e/support/`. One driver: `freebie_support_test.go`; in the browser `gives` and `getsOne` (`made.ts`).

## What a build has to answer to (default)
- `/admin/forms/{id}/freebie`: one post in parts with `give`=file|link, `link`, `link_name`, `subject`, `text`, `file`, the words before or behind the file; saved is 302 and "Saved."; "Add a freebie" leads to `?add=1`. `…/freebie/remove` asks first.
- A refused save is a 200 with the words at the field, a failed one 500 or 507 that says it isn't the file's fault. Words alone are saved without the file. 10 MB and a byte is "10.1 MB".
- A form with a freebie leads to `/f/{form}/thanks[/{key}]`, one without still to `/success` (T44 moves it). JSON has `thanks`, for every message of that form alike, also where the form has a page of its owner's.
- `thanks.html` may stand in a frame; the file is an attachment, octet-stream, nosniff, no-store. "We also send it to …" is the epic's; the picture has "sent".
- A gift is one per message with one key. Replacing keeps the freebie's id; removing and adding makes a new one. Keys stay in backups, none is in the file with everything (`freebies.csv`, `gifts.csv`, `freebies/<n> name`).
- A restore needs three times the copy's size and 100 MB free, and says how much is missing. Nothing says "Up to 100 MB" any more; the nginx of the guide needs `client_max_body_size 0` for the import.

## The review (F1 to F6)
- What a copy may say of a freebie is one table, `support.Freebies`, asked at four doors: `internal/store/freebies_copy_test.go` (both kinds of database, with `sqlfile.ErrWrongValue`, and the memory), the page (`freebie_copies_test.go`) and `org restore` (`internal/cli/freebie_test.go`). Keep the check of a freebie out of `soundValues`: `TestEveryColumnRefusesAValueThatIsNotItsOwn` puts in values that are no freebie.
- F2: `Freebie` may carry the number of its file; the tests take it from a read. F3: `internal/handler/backup_together_test.go`; the second is refused as one without room is, and one that says no length may have what the first leaves. F6: `store.PutAside` is the name, swept by a start of an install and of the service, there in `orgs/`.
- `TestAProgramInACopyIsGivenToNobody` needs the pages. A key from before then says "This is no longer given", and whoever comes next has the plain thanks (picks).

## Hints
- `Recoverer` in `router.go` also catches `http.ErrAbortHandler`, and would write the 500 page into a broken download. A key ends by `Limits.Now()`. The log names a form by `logline.ID`.
- The page has the file over the email, so the file comes before subject and text: put it aside on the disk, or read the words before the row is written. Never in memory.
- Without a script a browser sees no answer to 24 MB unless the program reads on for a while (a test allows 40 MB in all). With one nothing is sent.
- `static/start.js` breaks on a drop zone without `data-dropzone-submit`, and shuts the button of one that has it until a file is chosen: a link and words alone need it open.
- `readsItsOwnBody` has to know `/o/{org}/admin/forms/{id}/freebie`. Decide how long an upload to the service may take.
- On a phone the picture breaks "2027.pdf" inside; GRD-AC32 forbids that.

## Not drawn, so the owner sees a picture first
After 30 days; "This is no longer given"; a refused program, an empty file, a failed save; "only by email" and "Nobody gets it"; "A freebie is not in your plan"; the name of a link; no room for a copy.

## Not tested, or not here
- "Who got it", "See the email" and the sending are T42's: until then tests set the state of the run by SQL. "Made with Formward" is T44's. Whether a freebie may be saved while the plan lacks it is open.
- The freebie under a ready-made form is T39's, once both are there: they meet in `router.go`, `routes.go`, `hosted.go`, `submit.go` and the sections of `form_edit.html`.
- Not run: whole suites, `-race`, and the browser specs that name no freebie. Red on the base and not of this task, by name: the two of "stops", `TestTheReasonOfAnExceptionIsReadByTheCommandsAlone`.
