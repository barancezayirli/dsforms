# T41: the build

Part 1 (what lies beneath) and part 2 (the pages) are on `phase-4/t41-freebie`.

## Part 2, where things are
- Settings: `internal/handler/form_freebie.go`, the `/freebie` part of `form_edit.html`. `?see=1` shows the owner the page with the freebie, `?file=1` gives its file.
- Page of thanks: `internal/handler/submit_thanks.go`, `thanks.html`; routes in `mountVisitors`, on hosted by `h.thanks()`.
- A message is told of the page of thanks by `submit.go`; the plan by `Allowance.Freebie()` (`hosted/limits.go`).
- An upload has 10 minutes (`uploadTime`, `stop.go`); `readsItsOwnBody` names the address, also with `/o/{org}` for the outer router.
- A run of a freebie that nobody does (until T42) is left out of `RunsOf`.
- A ready-made form reads `[data-gift]` from the page of thanks (`form.js`, design E70).
- `Rooms.TakeRest` reads the free room once (N1).

## Copy that no design gives
- "This link has run out" / "Fill in the form again to get it."; "This is no longer given"; "This page is not there".
- "Nobody gets it for now."; "... only by email."; "... no email can be sent, so nobody gets it."
- "Email sending is off just now, so the freebie shows only on the thank-you page."
- "<name> is a program or a script, which can't be given. Choose another file, or give a link."; "<name> is empty. Choose another file.";
  "Choose a file."; "That is too long."; "That name is too long."
- "The upload broke off, so it was not saved. Send it again." and the same for "took too long"; "It was not saved, and nothing is wrong with the file. Try again."
- "That isn't a full web address. Start it with https:// or http://."
- "Name on the page" / "Leave it empty to show the address."; "Remove the freebie?" / "Whoever has it can no longer get it. This cannot be undone."
- "Any size the disk has room for" (backups, for "Up to 100 MB").

## Pictures
- `planning/qa/phase-4/T41/`, light 1280 and dark 390, each looked at beside `design/batch-3`. Not as drawn: "We also sent it", "Who got it",
  "See the email" (T42), "Made with Formward" (T44); a link also has "Name on the page" and "Remove".

## Open
- Red, a test that can't be met: `TestALineOfTheLogNamesARealID` asks for the id of the kind "form" for the two freebie posts, while
  `hosted_apart_test.go` sends them to `<form2>`; the lines name form2.
- Red from the base: `TestEveryLineThatCanHoldAnAddressIsKnown` (`export.go tell` is `toTell` now).
- Red until the owner's `sensitive=`: `TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview` (`ready.go`, T39's).
- An empty subject or text is saved: refusing it is T42's case.
- `formward org restore` asks for no free room first; a full disk fails it with nothing changed.
- A ready-made form that is sent again with the same key (an answer that was lost) gets the plain page: the gift is of the first try.
- "Who got it" and "See the email" are T42's.
- The nginx lines were checked against nginx.org; the links are in `docs/deployment.md`.
