# T41: the build

Part 1 (what lies beneath) and part 2 (the pages) are on `phase-4/t41-freebie`.

## Part 2, where things are
- Settings: `internal/handler/form_freebie.go`, the `/freebie` part of `form_edit.html`. `?see=1` shows the owner the page with the freebie, `?file=1` gives its file.
- Page of thanks: `internal/handler/submit_thanks.go`, `thanks.html`; routes in `mountVisitors`, on hosted by `h.thanks()`.
- A message is told of the page of thanks by `submit.go`; the plan by `Allowance.Freebie()` (`hosted/limits.go`).
- An upload has 10 minutes (`uploadTime`, `stop.go`); `readsItsOwnBody` names the address, also with `/o/{org}` for the outer router.
- A run of a freebie that nobody does (until T42) is left out of `RunsOf`.
- A ready-made form reads `[data-gift]` from the page of thanks (`form.js`, design E70).
- `Rooms.TakeRest` reads the free room once (N1). One `Rooms` for a program: copies, uploads, exports.
- The fix round: uploads are counted in `handler.Uploads` (2 an organization, 8 hosted); downloads by `fewAtOnce` and `whoseWithin`
  (6 a place, 16 an organization, 64 in all), an hour at most; `stop.go` ends one that stands still. The script sends the file last.

## Copy that no design gives
- "This link has run out" / "Fill in the form again to get it."; "This is no longer given"; "This page is not there".
- "Nobody gets it for now."; "... only by email."; "... no email can be sent, so nobody gets it."
- "Email sending is off just now, so the freebie shows only on the thank-you page."
- "<name> is a program or a script, which can't be given. Choose another file, or give a link."; "<name> is empty. Choose another file.";
  "Choose a file."; "That is too long."; "That name is too long."
- "The upload broke off, so it was not saved. Send it again." and the same for "took too long"; "It was not saved, and nothing is wrong with the file. Try again."
- "Other files are being uploaded just now, so this one was not saved. Try again in a moment."; "There is not enough room on the disk for this file, so it was not saved. Try again later."
- "The file you had chosen is too large to be sent along, so it was not saved. Take it away, then give the link." (without a script, over 40 MB)
- "That isn't a full web address. Start it with https:// or http://."
- "Name on the page" / "Leave it empty to show the address."; "Remove the freebie?" / "Whoever has it can no longer get it. This cannot be undone."
- "Any size the disk has room for" (backups, for "Up to 100 MB").

## Pictures
- `planning/qa/phase-4/T41/`, light 1280 and dark 390, each looked at beside `design/batch-3`. Not as drawn: "We also sent it", "Who got it",
  "See the email" (T42), "Made with Formward" (T44); a link also has "Name on the page" and "Remove".

## Open
- Red until the owner's `sensitive=`: `TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview` (`ready.go`, T39's).
- An empty subject or text is saved: refusing it is T42's case.
- "Who got it" and "See the email" are T42's.
- The nginx lines were checked against nginx.org; the links are in `docs/deployment.md`.
