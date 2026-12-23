# T7 build: accounts of the hosted service

## For T9, T12, T13 and T14

- `internal/hosted` holds the pages of the service that are in no organization. `hosted.go` makes it (`signup.New`) and registers `Routes` on the door: a page below no organization goes there.
- A state page (icon, title, sentence, one button or link) is `handler.StateData` in `templates/account_state.html`, shown by `Accounts.state`. `Do` chooses where its button sends.
- An email of an account: `written(...)` in `internal/hosted/letters.go`, sent by `Accounts.mail` inside `Work.Go`.
- The account page is `handler.UsersHandler.ShowAccount` with `templates/account.html`; a card only the service has goes inside `{{if .Hosted}}`. Routes: `appRoutes` under `if hosted`; handlers: `accountPages` in `routes.go`.
- First organization: `/verify/done` leads to `/admin`, where `Accounts.NoOrganization` answers whoever is in none.
- Wrong passwords: `Accounts.Try` (`handler.PasswordTries`), one count for every page that asks for one: count first, take back what was not wrong. Emails asked for: `Accounts.mayAsk`, with a kind.
- A new POST of the service is refused from another site without being named; one that others post to is named in `sentByOthers` (`hosted.go`).
- `hostedDeps.now` is the clock; addresses in emails are made of `BASE_URL`.
- A new page also joins the hosted entries in `e2e/pages.spec.ts` and `e2e/support/actions.ts`.

## Built

- An account that waits has `users.waits = 1` (`access.Migrate`).
- Limits: 5 wrong passwords from a place or 20 for an email, then 15 minutes, and after that as many as at first. Emails for one address, by kind: 3 at once, then one more every 30 minutes (a new password) or every 4 hours (a sign-up, a change of email). 20 asked from a place at once, then one more each minute.
- A browser in which somebody signed in, or chose a new password, keeps `formward_pass` for 30 days: its tries at that account are counted by themselves (5), whatever others try. The cookie holds while the account has the password it was given for (`Accounts.mark`, `access.User.Marked`); signing in again keeps its count. Every way to a new password tells `PasswordTries.SignedIn` of the account it wrote.
- The pages of a link say `strict-origin`: their forms name the service in every browser, and the address of the page is named to nobody.
- A reset link that was just used answers the account's password with "Password saved" to the end of its hour; it is kept in memory, so a restart answers "too old".
- The page to wait on waits up to 5 seconds for the mail server. No script.
- On the service, a wrong sign-in in the browser that signed up with that email leads to "Check your email".
- `scripts/build-icons.sh` also writes `templates/icons_hosted.html`.
- No stylesheet changed. `T2-same.go 4bc36a6` gives 0.

## Beside the drawings

- A link that stands alone is button-shaped, for a finger, so "Back to sign in" has no line.
- The terms' tick is the app's `field-pick`: a native box, 14.5px at weight 550, as drawn.
- Above the label "Email" in "Forgot your password?" there are 16px; drawn about 10.
- The password card keeps the install's sentence: this browser stays signed in.
- No "Delete your account" card (a later task).

## Words that no drawing has

"Too many tries. Try again in a few minutes." / "The email was not sent", "The email to X could not be sent. Try again in a moment." / "This is not the password." / "This is not your current password." / "It worked for 24 hours, and only once." / "You sign in with X from now on." under "Your address was changed" / "Connected agents stay connected." / "No organization yet", "You are not in an organization.", "Sign out". / "Invalid email or password. Just signed up? Open the link in our email first." / "Too many emails were asked for. The newest one still works." / "Too many emails were asked for. If there is an account, the newest one still works." / "We are sending a link to X. Open it to start. It works for 24 hours."

A post from another site is answered 403 with Go's own words, on no page.
