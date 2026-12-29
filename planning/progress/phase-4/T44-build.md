# T44 build, piece 1: the switch and the emails

Done: table `settings` (also carried by `org restore`), /admin/settings/branding for both kinds
with its menu entry, the plan's notice, the letter part, the sender's name on hosted when the
name is off, the page parts `made-with` and `settings-tabs` (no page asks `made-with` yet).

Where it is: `internal/handler/admin_branding.go` (named so that it gets strict review): the rule
(`shows`), `MadeWith` (visitor side: what can't be read shows no name), `Signed` (wraps a
mailer) and the page. Signed in `routes()` (sign-up), `newWorker` (install's lists),
`hosted.Background` (`StartSender`, `confirm`). The link's address stands in `templates/parts.html`.

Piece 2: pages of thanks and the ready-made form ask `made-with`; `ForFreebie`'s email and "See
the email" go by `MadeWith.Sign`; e2e/name.spec.ts; pictures.

Red on this branch for want of T39/T41/T42: the T44 tests that land on a page of thanks or give a
freebie. They are not new red against e2cbe26f. So `TestAnEmailToAVisitorComesFromItsOrganization`
does not run to its end; its email half was looked at with a throwaway test.

Test changes beyond the author's list: a row in `ways` of hosted_emails_test.go, `bool` in
`callsWith`, `Sender` left out of `filled` (it is in the head, in neither version).

Not run: -race, e2e, the whole root package and internal/hosted.
