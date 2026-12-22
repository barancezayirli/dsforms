# T17 · build stage

Branch phase-1/t17-multipart. All tests of T17-tests.md pass, `go test ./...` and `make e2e` (423) too.

## Decisions
- `readPost` (internal/handler/submit_fields.go) fills `r.PostForm` and `r.Form`, so the handlers read both kinds alike.
- `readsItsOwnBody` now names /f/ and /w/; `readPost` sets 64 KB or, for parts, 10 MB.
- A part's headers: 8 KB measured after reading; at most 16 KB taken off the body while they are read.
- A file field named `_redirect` is dropped in the reader: an address is never a file's name.
- A file whose name Go can't read is stored as "(file not kept)".
- A part with no readable `form-data` disposition refuses the post.
- `screen.Input.Files`; `SenderOK(fields, files)`; `score.DetailFields` leaves gibberish out for files.
- AGENTS.md §"Limits and headers" and one line of docs/mcp.md say the new limits.

## Known limits
- The filter reads the whole stored value, "(file not kept)" included: an owner's keyword "file" or "kept" hits every
  post with a file.
- Backslashes in names: Go's reader takes `\\` and `\;` as escapes (as `ParseMultipartForm` does), so a browser's name
  with those loses a backslash. Only one before the closing quote is repaired.

## Tried by hand
Chromium, a page on another port, the app on 18170: 9 MB taken; 11 MB and 20 MB (four tries) show "That was too long",
not the browser's connection error. On localhost only.
