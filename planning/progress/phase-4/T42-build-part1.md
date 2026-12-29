# T42 build, part 1: all that needs no page

## Built
- `letter.Name`: the one rule for a name in an email to a stranger (freebie, confirmation, email to everyone).
- `gift_keys`: the email's keys, apart from the page's, each with its own end. `takeUpRuns` renews them. They are in a copy and in no file of an organization.
- "Has it already" is decided in the transaction that claims the run (`hasIt`), by `gifts.person` (`sender.Mailbox`). An email that went with a key that works, one being sent, or an older one that waits in the inbox counts.
- `sender.Mailbox`: at gmail.com and googlemail.com, one domain, the dots before the "@" don't count. Its callers: `gifts.person` (one freebie per person) and, through `CountedBox`, the day's count of the service (`hosted/plan_mail.go`) and of an install (`handler.FewADay`). The address written to is as typed.
- `{{email}}` in every email to a stranger is without "+" and what follows it (`letter.fill`, `sender.Untagged`).
- The doer (`handler/owed.go`): what is given when it goes, one address only, plan, month, day, stop and five tries as every step.
- A day's emails count by `sender.CountedBox`: all domains beyond ASCII (also `xn--`) are one for what stands before the "@", without its dots.
- An install: `handler.FewADay` wraps the one mailer of strangers (confirmations, the submit's step when merged, freebie): three in 24 hours by `CountedBox`. The separate count of who comes back is gone.
- Store: `GiftLines` for "Who got it", `SendFreebieAgain` for the button, neither with a caller yet. A line answers two questions apart. `OnPage` and `Run` are the best that happened: an email that went, then one that waits, then why not; among equals, today's freebie before an older one. `Again` is the message the press sends for ("" for none), asked by `toSendAgain`, which the press asks too: nobody who has today's freebie is sent an older one. A line that has a button never says they have it (D2).

## For part 2
- The pages: recipients, "Send again", "See the email", subject and text on the freebie's page, pictures of what is not drawn.
- `POST …/again`: call `SendFreebieAgain`, then run the run it returns. "Not in the inbox any more" is `messageGone` (T42-tests.md).
- `Store.Gift(form, key)` takes the key of the page and of an email, so the page of thanks needs nothing new.
- `letter.GiftAt` is the address in the email.
- In "Who got it" the tag of an email that did not go reads "email not sent".

## Red
- The T42 tests that open a page of thanks or of the list, `TestWhoHasItNoMoreReadsSo` among them.
- These fail the same way without this build: `TestWhoeverWaitsForATurnOpensNothing` (internal/hosted), `TestACopyWithoutRoomIsRefusedBeforeItIsRead`, `TestUploadFormsReachTheirHandler`, `TestNothingOpensTheDataFileBesideSQLite`, `TestNothingSaysThatACopyMayHaveAHundredMegabytes`.

## Words that are not drawn
"Freebie sent", "Freebie not sent", "Freebie not sent yet", "No more emails to this address today", "They have it already", "It is no longer given", "No address".

## Older lists that grew
The shape (schema files, both GainsOnlyWhatTheDesignNames, the upgrade's two indexes, backup, takeout, the store's methods); `whoSends` for `FewADay`; `learnsOfALimit` for `MayGive`.
