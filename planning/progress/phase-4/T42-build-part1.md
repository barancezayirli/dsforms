# T42 build, part 1: all that needs no page

## Built
- `letter.Name`: the one rule for a name in an email to a stranger (freebie, confirmation, email to everyone).
- `gift_keys`: the email's keys, apart from the page's, each with its own end. `takeUpRuns` renews them. They are in a copy and in no file of an organization.
- "Has it already" is decided in the transaction that claims the run (`hasIt`), by `gifts.person` (`sender.Mailbox`).
- The doer (`handler/freebie_mail.go`): what is given when it goes, one address only, plan, month, day, stop and five tries as every step.
- A day's emails count by `sender.CountedBox`: all domains beyond ASCII (also `xn--`) are one for what stands before the "@".
- An install: `handler.FewADay` wraps the one mailer of strangers (confirmations, the submit's step when merged, freebie): three in 24 hours by `CountedBox`. The separate count of who comes back is gone.
- Store: `GiftLines` for "Who got it", `SendFreebieAgain` for the button. Neither has a caller yet.

## For part 2
- The pages: recipients, "Send again", "See the email", subject and text on the freebie's page, pictures of what is not drawn.
- `POST …/again`: call `SendFreebieAgain`, then run the run it returns. "Not in the inbox any more" is `messageGone` (T42-tests.md).
- `Store.Gift(form, key)` takes the key of the page and of an email, so the page of thanks needs nothing new.
- `letter.GiftAt` is the address in the email.

## Red
- The T42 tests that open a page of thanks or of the list.
- `internal/handler`: `TestWhatAVisitorTypesIsTextInTheConfirmation`, `TestANameInTheSubjectOfTheConfirmation`. They want a long name cut and a line break or "/" kept; E31 and ACT-AC37 now leave such a name out. The test author's to change.
- Older tests that count no first sign-up on an install, against `stranger_day_test.go`, for the lead: `TestWhoLeftAndSignsUpAgain` (leave_sending_test.go), `TestAnInstallConfirmsEachListThatSomebodyJoins` and `TestAConfirmationLeftOutForTheLimitIsLogged` (leave_limits_test.go), `TestAnInstallSendsEachTestAndEachConfirmation` (hosted_tests_sent_test.go), `TestThreeInAnyDayMeansTwentyFourHours` (leave_limits_test.go).
- `TestEveryoneWhoWritesToAStrangerIsCounted` names `freebie_mail.go Do`; it is `owed.go Do` now.
- These fail the same way without this build: `TestWhoeverWaitsForATurnOpensNothing` (internal/hosted), `TestACopyWithoutRoomIsRefusedBeforeItIsRead`, `TestUploadFormsReachTheirHandler`, `TestNothingOpensTheDataFileBesideSQLite`, `TestNothingSaysThatACopyMayHaveAHundredMegabytes`.

## Words that are not drawn
"Freebie sent", "Freebie not sent", "Freebie not sent yet", "The address has had its emails of today", "They have it already", "It is no longer given", "No address".

## Older lists that grew
The shape (schema files, both GainsOnlyWhatTheDesignNames, the upgrade's two indexes, backup, takeout, the store's methods); `whoSends` for `FewADay`; `learnsOfALimit` for `MayGive`.
