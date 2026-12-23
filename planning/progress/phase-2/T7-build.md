# T7 build: accounts of the hosted service

## For T9, T12, T13 and T14

- `internal/hosted` holds the pages of the service that are in no organization. `hosted.go` makes it (`signup.New`) and registers `Routes` on the door: a page below no organization goes there.
- A state page (icon, title, sentence, one button or link) is `handler.StateData` in `templates/account_state.html`, shown by `Accounts.state`. `Do` chooses where its button sends.
- An email of an account: `written(...)` in `internal/hosted/letters.go`, sent by `Accounts.mail` inside `Work.Go`.
- The account page is `handler.UsersHandler.ShowAccount` with `templates/account.html`; a card only the service has goes inside `{{if .Hosted}}`. Routes: `appRoutes` under `if hosted`; handlers: `accountPages` in `routes.go`.
- First organization: `/verify/done` leads to `/admin`, where `Accounts.NoOrganization` answers whoever is in none.
- Wrong passwords: `Accounts.Locked` and `Wrong` (`handler.PasswordTries`), one count for every page that asks for one. Emails asked for: `Accounts.mayAsk`.
- `hostedDeps.now` is the clock; addresses in emails are made of `BASE_URL`.
- A new page also joins the hosted entries in `e2e/pages.spec.ts` and `e2e/support/actions.ts`.

## Built

- An account that waits has `users.waits = 1` (`access.Migrate`).
- Limits: 5 wrong passwords from a place or 20 for an email, then 15 minutes; 5 emails at once for an address and 20 from a place, then one more each minute.
- `scripts/build-icons.sh` also writes `templates/icons_hosted.html`.
- No stylesheet changed. `T2-same.go 4bc36a6` gives 0.

## Beside the drawings

- A link that stands alone is button-shaped, for a finger, so "Back to sign in" has no line.
- The button of a state page is as wide as its text column, not the card.
- The terms sentence is 14px (drawn 15).
- The password card keeps the install's sentence: this browser stays signed in.
- No "Delete your account" card (a later task).

## Words that no drawing has

"Too many tries. Try again in a few minutes." / "The email was not sent", "The email to X could not be sent. Try again in a moment." / "This is not the password." / "This is not your current password." / "It worked for 24 hours, and only once." / "You sign in with X from now on." under "Your address was changed" / "Connected agents stay connected." / "No organization yet", "You are not in an organization.", "Sign out".
