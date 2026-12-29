# T44 build: "Made with Formward" before visitors

Done: table `settings` (carried by `org restore`), /admin/settings/branding for both kinds with its
menu entry and the plan's notice; the name on the pages of thanks, the ready-made form, and every
email to a visitor ("See the email" too); hosted emails come from the organization when it is off. A
form without a page of its own leads to `/f/{form}/thanks`; "See our page" too. base-w32 is merged.

Where: `internal/handler/admin_branding.go` has the rule (`shows`), `MadeWith` (what can't be read
shows no name), `Signed` (wraps a mailer and keeps a plan's `MayGive` and `Brand`) and the page.
Pages ask through `VisitorPages.Named`; nil (the front door) is no name. The link's address stands
in `templates/parts.html`: github.com/barancezayirli/formward, which is not there yet.

Differs from the drawings: the email has "Made with Formward" as its last line, and the form's or
organization's name at the top (E71), where `email.freebie.file` draws ours. The plan's notice has
the words that box already had. No "Usage data" tab (not built). Not drawn: an admin's tabs without
"Data", an organization's switch off, thanks after 30 days or with the freebie removed, with the name.

Red, as on base-w32: the mail guard on "See the email", `TestWhatAPersonTypedIsTextInABroadcast`,
`TestAPageOfAnInstallAsksNoMoreThanItDid` (recipients asks 10, listed 7), and the review guard on
`ready.go`.

For the test author: the state 'the ready-made form, with our name' (e2e/support/pages.ts) lacks
`look: 'light'`; with it the state passes. Merge conflicts in test lists were put together as both
sides had them; `settings` moved behind `runs_taken_off` in two sorted lists.

Not run: -race, the whole root package or internal/hosted, the other browser specs.
