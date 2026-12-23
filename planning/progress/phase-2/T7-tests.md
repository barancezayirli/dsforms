# T7 · tests stage

One commit with `Tests: T7`. Driver: `hosted_browser_test.go` on T5's `hosted`: a browser that finds fields by their label and buttons by their words, and a mailbox. Addresses, parts and code are the builder's, but for the picks below.
Red: `tdd.sh red -- go test . -run '^<name>$'`, `./internal/service`, `./internal/config`, `make e2e E2E_ARGS=accounts.spec.ts`. In `internal/service` one at a time until the stubs are gone.

| Criterion | Tests |
|---|---|
| ORG-AC1, AC2 sign-up, the newest holds, never verified, twice at once | service: `signup_test.go`; pages: `hosted_signup_test.go`, TestCreateAccountIsPressedTwice |
| ORG-AC2 signs before the "@" | service: TestWhatIsNoEmailIsRefused (`notOne`) |
| ORG-AC3 an old, used or older link | TestALinkToVerifyThatNoLongerWorks, TestANewLinkFromThePageOfAnOldOne, TestALinkThatIsNoLongerTheNewest, TestALinkJustBeforeItsEnd |
| ORG-AC4, D16 a new password, two tabs | `hosted_reset_test.go`; service: TestANewPasswordByALink, TestTwoTabsWithOneResetLink |
| ORG-AC5 signing in, the password on the account's page | TestSigningInWithAnEmail, TestTheSignInPageOfTheService, TestThePasswordIsChangedOnThePageOfTheAccount |
| ORG-AC6 another email | `hosted_address_test.go`; service: TestANewEmail… (2), TestTwoPeopleTakeOneNewEmailAtTheSameMoment |
| ORG-AC7 slowed down; an email that can't be sent | `hosted_slowed_test.go`; TestAnEmailThatCanNotBeSent, TestNothingIsPromisedThatWasNotDone |
| ORG-AC34 nobody is told; a link opened alone; no secret kept | `hosted_untold_test.go`; TestALinkDoesNothingByBeingOpened, TestInAnotherBrowserTheLinkAsksForThePassword |
| ORG-AC10 notices | TestANoticeOfTheServicesOwnPagesStaysThere |
| ORG-AC29 an install | TestAnInstallHasNothingOfTheService: green now, and has to stay |
| each drawn state, no script, keyboard | `e2e/accounts.spec.ts` |

After the review: a post from another site is refused by the service (`hosted_other_sites_test.go`), and signing in after a sign-up is answered alike for every address (TestSigningInBeforeTheLinkWasOpened, TestSigningInMakesNoOtherSignUpOnesOwn, TestATryBeforeTheLinkWasOpenedIsAWrongOne, TestNobodyIsToldWhoHasAnAccount). What only the service has stands in `onlyOnTheService` (`e2e/support/hosted.ts`): a new page, form or sentence there joins the way through all of them in `accounts.spec.ts`.

What else holds since the strict review, in `hosted_day_test.go` where nothing else is named:

| What holds | Tests |
|---|---|
| Nothing that is left after asking with an address says whose it is (AC34): links, the page to wait on, what may be asked next, over two days | TestWhatIsLeftAfterAskingIsTheSame (every way of `asksOfAnAddress`: a new one is in it by itself), TestTheDayOfASignUpIsTheSame; service: TestALinkToAChangeThatIsRefusedEndsTheOneBefore, TestARefusalIsAWriteToo (a write that changes nothing is none to SQLite) |
| Emails to one address by kind: 3 at once, then one every 30 minutes (reset) or 4 hours (sign-up, change); the newest link works (AC7) | TestSheGetsInWhileSomebodyAsksForHerAddressAllDay, TestADayOfSignUpsFillsNoMailbox; `internal/hosted`: TestWhatIsAskedTooOften, TestACountIsKeptForAsLongAsItLasts (a round of the sweep drops no count that still runs) |
| Her browser has a count of its own, and a lock that has ended begins anew (AC7) | TestSheGetsInWhileSomebodyTriesAllTheTime, TestOneWrongTryDoesNotShutOutForLonger, TestThePageOfTheAccountWorksWhileSomebodyTries; `internal/ratelimit` |
| That count is of one account with the password it was given for, and signing in again keeps it (AC7) | `hosted_own_count_test.go`; `internal/hosted/own_count_test.go`: a cookie that is cut, changed or another account's, a password changed in the moment before the answer, nothing of the password to be read in it |
| A try is counted before it is compared, and taken back when it was no wrong one (AC7, AC29) | TestATryIsCountedBeforeItIsCompared (an install in `internal/handler`, each page in `internal/hosted`), TestWhatIsNoWrongTryIsTakenBack; `support.Gate` holds the comparisons up |
| A link is for the email there is (AC4, AC6) | service: TestALinkIsMadeForTheEmailThereIs, TestALinkIsAskedForAsTheEmailChanges |
| The page to wait on says what became of the email (AC7) | `internal/hosted`: TestThePageToWaitOnSaysWhatBecameOfTheEmail (5 seconds of a clock that a test turns, so wait with a timer), TestAnEmailThatIsRefusedIsToldAtOnce |
| "Save password" pressed twice (AC4) | TestSavePasswordIsPressedTwice |
| How long an email may be (AC2) | `notOne` and `longest` in the service |
| The pages of a link name the address of the service alone, and every browser can send their forms (AC34) | `hosted_link_form_test.go`: each way to such a form is in `formsOfLinks` |
| Every post comes from the service's own pages, but for `fromAnywhere` (AC34) | TestEveryPostOfTheServiceComesFromItsOwnPages walks the route table: the door's handler stays a `chi.Router` |
| What is counted ends: every map of `Accounts` and of its limits is empty three days later, a new one too; elsewhere whoever makes a limit sweeps it | `internal/hosted`: TestWhatIsKeptOfSomebodyEnds; `layout_test.go`: TestWhatIsCountedIsSwept |
| Nothing typed is nothing tried; every spelling of an address is one | `internal/hosted`: TestNothingTypedIsNothingTried, TestEverySpellingOfAnAddressIsCountedAsOne |
| Cookies, rounds, the log, a password of another account | `internal/hosted`: from TestThePasswordOfAnotherAccountIsNoneHere on; TestNoSecretIsInTheLog |
| With roles (T8) | the door's routes say why they ask for no role, one's own account is every role's (`roles_routes_test.go`, TestEveryRoleHasAnAccountOfItsOwn); `looksRight` of `e2e/support/state.ts` looks at a state whole, for both specs |
| One width and one gap for the button of every state | `accounts.spec.ts`, the way through all of them |

A test that counts emails calls `settled` before it asks for the next one of the same address, and counts with `lettersTo` or `lettersOfAccounts`: a waitlist's email goes out some time after its organization is opened.

A rough build in a throwaway copy turned all green, three times with `-race`; none takes 8 s. 51 lines broken there one by one were each noticed.

## For the builder

- Stubs, `internal/service/signup.go`: `SignUp`, `Verify`, `SetPasswordByLink`, `SetEmailByLink`, `DropUnverified`; `ErrNotVerified`; `config.Hosted.Terms` (TERMS_VERSION). `UseLink` is gone: each link does its thing in the write that uses it. What a method answers with is read in that write too, not after it.
- `CreateSession` refuses who waits. `DropUnverified` belongs in the hourly sweep.
- `hostedDeps.now` is the clock of every count, cookie and link here. Links are made of BASE_URL, never of the request's host.
- Whose sign-up it is has to be known before its email goes out: somebody may press "Send it again" as it arrives.
- These guards ask for a line of yours (`Test change:`): question_test (`needNoQuestion`), look_test, visit_test, wiring_test, root_guard_test, layout_test with `sensitive=`, and in `internal/handler` name_test and templates_test; `docs/configuration.md` for TERMS_VERSION.

## Questions, with my pick

1. Which version of the terms is kept? Pick: a required setting, TERMS_VERSION.
2. After a reset, who gets in while the email or the place is slowed down? Pick: the browser of the reset, for that account alone.
3. An email that can't be sent is told on the page that waits, once the server has refused it. For "forgot" and another email the page can't say so: it would tell who has an account. Pick: the log alone there.
4. The card for another email has a field "Current password", which is not drawn. Pick: yes, the epic asks for it.
5. A link for another email opened where that account isn't signed in asks for the password. Pick: yes, as when signing up.
6. An email needs a domain with a dot, as auth.signup.2 is drawn. Pick: everywhere an email is read.
