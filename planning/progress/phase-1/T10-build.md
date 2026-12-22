# T10 · build stage

Commits: `af89bd0` internal/sender · `bd2b74c` internal/letter · `1132745` mail · `e32d183` the four emails · `409c286` docs · `63b4a55` two measures and the pictures.
At `63b4a55`: `go test ./...` green, run-gates.sh exit 0, `make e2e` 328 passed. No test was edited.

## Decisions
- `Letter` has two fields more than the design's: `Mark` (the round "f" beside our own name) and `Quoted` (a visitor's text sits in a box, an owner's does not). `internal/letter/letter.go`.
- The time and IP address stand under the button: "Received on Jan 2, 2006 at 15:04 UTC from <ip>." (`internal/mail/new_message.go`).
- The text of a message is cut by `sender.Excerpt`: at a whole word, and inside a word only when it is longer than 100 characters.
- An address with a second "@" or a line break inside it is refused with its reason (`bareAddress`, `internal/mail/message.go`).
- The daily list reads each form's name with `GetForm` (added to `DigestStore`), once per form; a form that can't be read is shown by its id, as on the quarantine page.
- Reasons in the daily list are `heldRow.Rules()`, so each is named once.
- A look that changes in `static/app.css` is changed in `internal/letter/letter.html` too; its comment lists the tokens.

## For the ui-checker
Pictures: `planning/qa/phase-1/T10/`, 1280 and 390, light and dark, in Chromium. The digest with many held is the 50 newest of 123.
Measured at 1280 (design at 1440, so x less 80): card 560 wide at x 360 (design 560), top 74 (74), 73 for a waitlist (73);
field values 146 from the names (148 to 152), at 390 93 (88); button top 380 few (380), 549 many (549);
card height, few 427 (383) and many 618 (595), both taller by the time line; digest few 520 (519), at 390 570 (573); waitlist 243 (242).
Known differences: the time line, "are waiting", the app's words for reasons, no "Leave the list", no "Made with Formward".

## Fix round
Commits: `1c93bb7` addresses and head · `27c9848` time limits · `ee0750f` names in waitlist emails · `1b30743` layout and words · `dae203f` docs, workflow.conf.
- One place each: addresses and SMTP_FROM `internal/mail/address.go`; limits and "not confirmed" `internal/mail/smtp.go`, recorded in `broadcaster.RunOnce`; a waitlist's name `emailName` in `internal/letter/letter.go`, the address rule `internal/letter/address.go`; the cuts `internal/sender`.
- `Letter` has `By` (the typed name a title begins with) and `MoreFacts`, `MoreBody`, `MoreItems`. `Fill` is now `fill`: `ForWaitlist` is the only way in.
- The talk with the server stops after 1 MB of answers.
- Pictures taken again. Button top at 1280: few 380, many 580 (design 549, the "more fields" line now stands above it); card: few 427, many 628.


## Last round (N4 to N7)
Commit `a2ef4ff`. Gate 6/6 (`T10-gate3.out`); both fuzz tests 150 s each.
- N4: `sender.ReadsAsItself`, asked at the sign-up door; `ReadAddress` moved to `internal/sender/address.go` with it, since `handler` doesn't import `mail`.
- N5: `internal/letter/address.go`; the list of endings is gone. `www` counts with any of the four dots. Control characters that end no line are skipped when a name is judged, as what nobody sees is.
- N6: `letter.ForWaitlist`. N7: `bounded` in `internal/mail/smtp.go` notes the `HELO` line, as `smtp.Client` doesn't tell the greeting.
- N8 (takes N7 back): `logIn` in `internal/mail/smtp.go`, commit `a127b53`; gate 6/6 on the third run (`T10-gate4.out`), the first two had one test over the time limit under load.

## T10-1 again (T10-8 to T10-11, T10-13, F1 to F4)
Commit `62fe198`, and the one after it for `sender.Bare`. The cause: SMTP_FROM was searched for the first word that is an address, before anything looked at "<...>", so an "@" in a name won over the sender.
- One rule in one order: `findSender` in `internal/mail/address.go`. (1) the whole as email writes it; (2) the address behind the only "<"; (3) of several, the text up to the first "," or ";" that leaves one to be read; (4) without "<", the first word that is an address. What stands before the address is the name. `isOne`, `split` and `unquoted` are gone.
- F3: `InBrackets` in `internal/sender/address.go` is the one reading of "<...>", for a sender and a receiver. A receiver that ends with ">" and has no single address there is refused.
- `sender.Bare`: an address without the quotes it needs is taken only when it can be read once it has them, and the dot at the end of a domain goes. The first gate found "hello@acme.example." in a head, which no email program reads.
- T10-9: `sender.Setting`, for SMTP_FROM and DIGEST_TO; also quotes inside quotes come off.
- F4: "digit" is every number of Unicode, so "²" too.
- New test: `internal/sender/address_test.go` (a receiver with a ">" and no "<"; which bare addresses can be read).
- `FuzzTheSenderIsTheAddressInTheSetting` sends real emails and can use up this computer's local ports ("can't assign requested address"). Run it as `-parallel 1 -fuzztime 20s`, three times, with the ports free again between.
