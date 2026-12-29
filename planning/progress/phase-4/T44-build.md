# T44 build: "Made with Formward" before visitors

Done: table `settings` (carried by `org restore`), /admin/settings/branding for both kinds with its
menu entry and the plan's notice; the name on the pages of thanks, the ready-made form, the page to
leave a list (as its mark and tab title), and every email to a visitor ("See the email" too); hosted
emails come from the organization when it is off. A form without a page of its own leads to
`/f/{form}/thanks`; "See our page" too. base-w33 and t44-lists (bf9eeac6) are merged.

Where: `internal/handler/admin_branding.go` has the rule (`shows`), `MadeWith` (what can't be read
shows no name), `Signed` (wraps a mailer and keeps a plan's `MayGive` and `Brand`) and the page.
Pages ask through `VisitorPages.Named`; nil (the front door) is no name. `goneNamed` is for a page
that says something is not there: on hosted never the name. The link's address stands in
`templates/parts.html`, and is not there yet.

What goes wrong at an address for visitors (a panic, a page that can't be made, 404) says no name:
`handler.Addressed`, asked by every router, decides it by the address, and 404.html and 500.html go
by it. The admin's own are "/", /admin and below, on the service also below /o/{org}; every other
address, the account pages too, and every address nobody knows has no name.

Differs from the drawings: the email has "Made with Formward" as its last line, and the form's or
organization's name at the top (E71), where `email.freebie.file` draws ours. The plan's notice has
the words that box already had. No "Usage data" tab (not built). Not drawn: an admin's tabs without
"Data", an organization's switch off, thanks after 30 days or with the freebie removed, with the
name, the page to leave a list without the name.

Older tests that do not know the name yet are listed in the report to the lead.

Not run: -race, the whole root package or internal/hosted, the other browser specs.
