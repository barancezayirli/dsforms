# T17 · tests stage
Commit: the one with `Tests: T17`. No stub: every test speaks to the program from outside, so the names are the builder's. All
were green together on a rough build in a throwaway copy, and 36 breaks of it each turned one red.

| Item | Test (sent_in_parts_test.go unless said) | Now |
|---|---|---|
| AC50, R22, 1 | `TestAPostMeansTheSameHoweverItIsSent`: 48 posts to forms and waitlists, sent as always, as Chrome and as Go's writer do; answer, place to go to, what is stored, then emails, chat service, export, agent and rule counts | red |
| AC50, 5 | `TestAPostThatBreaksOffIsNotTaken`: cut after every byte | red |
| AC50, 4, 5 | `TestWhatIsNoFormInPartsIsNotTaken`: 13 broken posts, and 7 on the other side of each limit | red |
| AC50, 2 | `TestTextHasOneLimitHoweverItIsSent`: 65,536 bytes and one more | red |
| AC50, 6 | `TestWhoMayNotPostUploadsNothing`: 429 and a form that is gone read no byte | green, red on a break |
| D26, AC51, 3 | `TestAChosenFileIsNamedAndNotKept`: stored, page, email, chat service, export, agent, waitlist's export | red |
| D25, AC51, 3, 7 | `TestAFieldForAFile`: 24 combinations of files and texts | red |
| AC51, 3 | `TestAFilesNameIsTextLikeAnyOther`: 21 names, and 12 headers that make no sense | red |
| AC51, 3 | `TestAFileMakesNoMessageLookLikeSpam`, `TestAnAdvertInAFilesNameIsJudgedAsTyped`: adverts as a file's name and typed, points for points | red |
| AC51, 2, 5 | `TestAPostWithFilesMayBeTenMegabytes`: 10,485,760 bytes and one more, and posts without an end | red |
| AC51, AC50, 2, 4 | `TestNothingOfAPostStays`: 9 MB in 13 forms; memory, folders and log looked at after each megabyte | red |
| AC51, 6 | `TestSlowUploadsHoldUpNobody`: 40 halfway, then the rest or a lost connection | red |
| R22, D26 | `TestTheGuidesSayHowAFormMayBeSent`: README.md and docs/waitlists.md, also 64 KB and 10 MB | red |
| R22, D26 | e2e/multipart.spec.ts: another website with `fetch` and `FormData`, and with a plain form | red |
| T14-7 | visitor_pages_test.go: a post in parts is taken now; the hidden field in it | red |
| AC4 | upgrade_use_test.go: the one old answer that changes, "a form that sends files" | red |

## For the builder
- Name the new file `submit_….go`: `sensitive=` covers it then, or layout_test.go fails.
- Go says io.EOF for a post cut off inside a part's headers, the same as for its end. Give the reader io.ErrUnexpectedEOF (after a line end) in place of io.EOF.
- `NextPart` keeps up to 10 MB of headers: the reader below it needs a limit while headers are read. `r.MultipartReader` also takes multipart/mixed: not wanted.
- `ada@example.org (file not kept)` is a good address for net/mail (a comment), so a file must be known as one, not by its words.
- Two photos, "IMG_4711.JPG", are 6 points of gibberish and held today. Typed text that ends in "(file not kept)" is judged as typed.
- Browsers write `"`, CR and LF in a name as %22, %0D and %0A and leave "%" alone (HTML standard); only those three are read back. Of a file's name the part after the last `/` or `\` counts.
- A part whose header has any `filename` is a file, also one Go can't read (`filename*=UTF-9''…`); a field may be called "filename".
- The names of files count to the 64 KB. Errors of mime/multipart quote what was sent: the log may not.
- `FormValue("_honeypot")` stays in submit.go or waitlist_submit.go (TestREADMEDocumentsOnlyFieldsThatExist), `_redirect` in `redirectTarget`.
- Try a file of 20 MB in a real browser: a server that answers and hangs up while the browser still sends can show no page at all.

## Decided since (lead)
- A file's name is judged as typed text is; only the check for letters that are no word leaves it out, known by how it was sent.
- The filter sees the name alone: never "(file not kept)", which all others see (`TestTheFilterNeverSeesTheWordsBehindAFilesName`, red on 0ebea7a).
- The README has the line about `mode: "no-cors"`: the script can't read the answer, so it can't tell whether the message was taken.
