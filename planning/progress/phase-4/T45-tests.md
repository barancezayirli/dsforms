# T45: the tests, before the build

Commits with `Tests: T45`. Each new test was run alone by `tdd.sh red` and fails at a stub or an assertion. TestAnInstallHasNoLinkThatEndsEmails is green and stays so. Its red was seen in a throwaway copy whose email had the link. All were green on a rough build that is not here.

Where they are:
- the main database: `internal/service/notice_ending_test.go`; the email and its reason: `internal/mail/ending_test.go`; what the sender is given and asks: `internal/hosted/notify_end_test.go`, and a case in `steps_test.go`
- the whole program: `hosted_notify_end_test.go` (all forms, two organizations, owed emails, "Try again", a yes again, a form that is gone, members, dead links, a race), `hosted_notify_end_wrong_test.go` (trouble, put back, heads, names, the log, an install)
- after the review: `hosted_notify_end_late_test.go` (no email goes after the no was answered, in each way that one goes out), and in `notice_ending_test.go` the link of an old email after its member left
- a browser: `e2e/notify-end.spec.ts` (1280, 390, both themes, axe, without a script); each state of the page and of the form in `e2e/support/service-pages.ts`
- after the second look: which addresses a form keeps when it is put back, by every way an address stands (`internal/cli/putback_test.go`); a member who leaves while their email is counted (`notify_end_test.go`). `dbfail.WhenCounted` has something happen at that moment, here and in the late no

Lists that have the new address and are red until it is there: TestEveryRouteIsCalledInTheProof, TestEveryPostOfTheServiceComesFromItsOwnPages, TestThePostsOfTheServiceComeFromItsOwnPages, TestEveryFormThatChangesSomethingAsksFirst.

Stubs: `internal/service/notice_ending.go` (NoticeEndKey, LookAtNoticeEnd, SayNo), and the fields that nothing fills yet, `NoticeAddress.SaidNo` and `handler.Consent.SaidNo`; `store.WhySaidNo`. `SendingOutside` and `SendNotificationOutside` take `ends`, the whole address of the link, and the call passes "" for now.

What the tests ask for beside the task's words (default):
- `GET` and `POST /notify/end/{key}`; the key is in `notice_addresses.end_key` as it is, because each email needs it again, and the no in `said_no`. A no takes the yes and a link that is out; a yes takes the no; the key stays for good. It has 22 signs or more that an address can have
- "End these emails" is the last link in both versions of the email, and the only one. The question names the organization and "all forms of", never the address; nothing is to press after the no
- a dead link is 404, "This link does not work"; trouble is 500 and says neither that nor "You get no more emails"
- the form's settings and the step's page say "sales@lind.example said no to these emails." with "Send the link"; while that link is out, they say what they say of any link
- a test email there is not sent: "This address said no to these emails, so it gets no test."; the note of an email left out is `said_no`, "The address said no to these emails"
- a no stands through joining and leaving the organization

Not drawn, so the owner sees a picture of each: the page's four states, the line in the foot, the box after a no, the words for a test.

Hints:
- `NoticeEndKey` makes the key when an email first needs it, so an address from before the update has one; two messages at once read it again inside the write
- a mail server may quote the link in its refusal: take the key out of the reason before it is stored or logged
- put back asks the main database which addresses are known: one with a no is known too, or the step loses it

Where others meet: `theStepPages` and `question_test.go` (T36, T37, T39, T41), `service.Main`'s lists in `failing_test.go`, `deleting_test.go` and `removing_test.go`, `hosted_apart_test.go`, `e2e/support/service-pages.ts`; `store.Why…` with T36.

Question (default): a no goes when the whole account of that person is deleted (PAY-AC39). Nothing goes there without a new yes, and a save would ask once more.

Not tested: an email that the mail server already has may arrive; the whole service restored from a backup of before the no, which loses it. Not run: whole suites, `-race`. Red on the base already: TestEveryMethodOfTheMainDatabaseIsAskedWhatItSaysInTrouble (StepsDueOfMany) and TestAnUpgradeGainsOnlyWhatTheDesignNames.
