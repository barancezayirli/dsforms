# T11 quarantine: the build

Commits 59916cd (screen), 929379d, 6378c10, a2a00b6, 60f79d8 (the findings), 33ba7d9, 2990cae (merge, last points). Pictures: `planning/qa/phase-1/T11/`.

## Where each thing is decided
- Pieces (`Vary`, `no-store`): `piece()`; unreadable forms: `ReadableForm` (`internal/handler/admin_request.go`).
- Place in a list: `Place.Query`. Focus after an action: the redirect's `focus`, else the notice.
- Emptying: `Store.NewestHeld` / `ClearShownHeld`. Sends: `sendLater`. Addresses: `internal/screen/internal/addr`.
- Phone history: `static/app.js`, `showHeld` / `adoptHeld`; focus: `focusOn`.
- Shared parts `field-tick`, `reasons`; both lists under `.list-rows`.

## State
- `go test ./...` passes; `make e2e` 418 passed.
- Dead rules: `rules.CanMatch`, beside `matches`; `screen.SenderAddress` asks it too. Domain: `addr.InDomain`.
- Commit groups follow the files, which several findings share.
- A hand-typed rule such as `@example.com` is still saved, and then named as dead.

## Differs from the picture, and why
- Fields before the text. The bar has "Not spam" and "Delete".
- A phone shows the list or one message; the open one hides the number strip and the head's line.
- The long rule example has a line of its own, and is 10.5px on a phone, to be read whole.
- At 320 px a word of the number strip is hyphenated.

## Copy no design gives
- "Nothing to show" / "This submission is no longer held. It was given back to its form, or deleted."
- "Nothing was ticked, so nothing was done."
- "Delete 1 [held] submission? This cannot be undone." / "Delete N [held] submissions? ..."
- "N submissions deleted." / "K that arrived meanwhile are still held." / "N submissions are held now, more than the page showed, so nothing was deleted." / "The quarantine could not be emptied."
- "N submissions are back in their forms, unread." / "Notifications that were held back are on their way." / "That submission is no longer held."
- "A rule can't be made of X, because it is not an email address." (and the domain, IP, range, keyword forms), "Type what the rule is for.", "That kind of rule does not exist.", "That rule already exists.", "That rule could not be saved."
- "N rules can never match, so they filter nothing.", and for each dead rule a sentence on what is wrong and what to do (`deadReason` in `internal/screen/screen.go`).
- "Held message from X" (name of the panel), "Select", "Remove", "Delete" (unseen column names).
