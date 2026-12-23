# T9 · build stage

## Part A (rules and data): commits 315bf23, 798eb46, 682b17d, 2cb8b1c, 7f8e6a2

`scripts/go-test.sh` passes on service, store, hosted, orgs, ratelimit, sender, letter. `T2-same.go 4bc36a6 HEAD`: 0.

### What part B calls (`service.Main` unless named)
| Call | Gives, and the refusals to tell apart (`errors.Is`, `errors.As`) |
|---|---|
| `ReadName(typed)` | the name as kept; `ErrNoName`, `ErrLongName`, `ErrNameIsALink`, `ErrNameIsHidden` |
| `CreateOrganization(name, user)` | `Organization`; reads the name itself (the four above), `ErrNotOpen`, `ErrOneOnFirstPlan` |
| `RenameOrganization(id, name)` | the four of the name, `ErrNotFound`. Asks nobody: the route names `roles.Name` |
| `CreateInvite(Invite{Organization, Email, Role, By, Until})` | secret, `Invite`; `ErrNotAnEmail`, `ErrMayNotInvite` (also an admin and an owner's role), `ErrAlreadyMember`, `ErrOwnersInvite`, `*plan.FullError` |
| `Invites(org)`, `TakeBackInvite(org, id, by)` | those that wait; false for none, `ErrMayNotInvite`, `ErrOwnersInvite` |
| `LookAtInvite(secret)` | `Invite` that waits, else `ErrNotFound`. Says nothing of who is a member |
| `InvitesTo(user)` | invites to their verified email (for the menu), oldest first |
| `Join(secret, user)` | `Membership`; `ErrNotFound`, `ErrForSomebodyElse`, `ErrNotVerified`, `ErrAlreadyMember` (the invite is gone), `*plan.FullError` (it goes on waiting) |
| `JoinInvited(id, user)` | as `Join`; `ErrNotFound` also for another's or an unverified account |
| `DeclineInvite(id, user)` | `ErrNotFound` as above |
| `JoinAnew(secret, password, terms)` | `access.User`, `Membership`; `ErrNoTerms`, the password's (`access.CheckNewPassword`), `ErrNotFound`, `ErrEmailTaken` (sign in instead), `*plan.FullError` |
| `SetRole(org, user, role, by)` | `ErrMayNot`, `ErrOwnersOnly`, `ErrNotFound`, `ErrLastOwner` |
| `RemoveMember(org, user, by)` | the same; `by == user` is leaving, `ErrMayNot` for no member |
| `Organization(id).DatabaseToMake`, `DatabaseMadeLater(id)` | the mark; `orgs.Options.ToMake/Made`, wired in `newDoor` |
| `hosted.(*Accounts).MayInvite(org, by, email)` | "" or the refusal sentence; takes one off each count |
| `hosted.SettleLeavers(main, org, store)` | takes leavers off the forms; an error leaves the note |
| `store.FormsTelling(email)` | the forms to name before a removal; `StopTelling` is what `SettleLeavers` uses |

### To do in part B
- Ask `MayInvite` before every `CreateInvite`, also "Send again", which is `CreateInvite` with the role of the one that
  waits (the earlier link ends). A count is used also when `CreateInvite` then refuses.
- After `CreateOrganization`: `orgs.Make(id)`. A death or a failure in between is mended at the next opening.
- After a removal or a leave: `SettleLeavers` inside `orgs.Use`. `FormsTelling` gives the names to show, before it.

### Decisions
- A leaver is noted and dropped by triggers on `members` (`service/schema.go`). Deleting an account notes none (phase 3).
- The mark is a column, `organizations.to_make`; rows from before have 0.
- A replaced invite takes no further place, also over the plan. Letters of a name: `sender.Letters`; over 480 runes is long.
- `Usage` counts people by the same query as inviting and joining (`people`).

### Red until part B (package `.`, `go test ./...` at 2cb8b1c)
Every test of `hosted_organizations_test.go`, `hosted_members_test.go`, `hosted_accept_test.go`, `hosted_leaving_test.go`
that was failing there asks for a page; so do TestEveryRouteSaysWhoMayUseIt, TestWhatIsAnothersIsNotThere,
TestEveryPostOfTheServiceComesFromItsOwnPages, TestThePostsOfTheServiceComeFromItsOwnPages,
TestTheFormOfALinkIsTakenFromEveryBrowser. e2e was not run.

### Red and not part B's
`internal/cli` TestAStrangersWordsStayOnTheirLine makes an organization with a line break in its name, which
`CreateOrganization` now refuses. It needs to write that name to the database, as `roles_pages_test.go` does.

## Part B (pages, menu, letter, way in): commits f875e85 to 2bae31a

All T9 tests of the `Tests:` commit pass, and `internal/hosted/organizations_test.go` keeps the package over its
coverage minimum. Pictures, light and dark at 1280 and 320:
`/private/tmp/claude-501/s/304821669649/scratchpad/t9b-shots-Dd4E/` (named after the drawn states).

### Where it is
- Pages: `internal/hosted/{organizations,members,invites}.go`; what they are given, `internal/handler/admin_people.go`.
- The menu of organizations: `templates/base.html` (`details[data-switch]`), `hosted.Places`; Escape in `static/start.js`.
- No CSS changed: an install is served the same bytes (`T2-same.go`).

### Differs from a drawing
- No tabs, Plan, Data or delete: there are no such features. Roles say what they can do today.
- The menu opens in place, not as a card; its rows carry an icon, not an initial. A waiting invite shows no initial.
- Join and "No, thanks" are stacked. "Save" stays by a role, shown once another one is picked (a script that sends on
  choosing would act on each step of the arrow keys).
- A full organization says "No place is free for another one. Nothing changes for you.", with no upgrade.
- The question before leaving has "Cancel" and "Leave <name>". The old invite names nobody.

### Words no drawing has
Signed out with an account ("Sign in as <email> to join."), "You are in <name> already", "Sign out" under the first
name, "Saved.", and the notices naming the forms an address was taken off.

### Left
- `wf test-check` waits for the test author to accept the changed lists (each commit has its `Test change:` lines).

## Fix round, step A
- S1: `former_emails` (main database) is written by the triggers; `leavers` then holds every address. `users_gone`
  now deletes the memberships first, so `members_gone` is the one place for what ends with them.
- C1: `internal/hosted/kept.go`. "Send it again" names its address; "Send a new link" names none and leads to
  `/verify`, which says where it sent.
- One way to end a session: `handler.EndSession`; `handler.EmptyBrowser` for the header alone.
- A notice names the first three forms in alphabetical order; a question names all.
- Red and step B's: L1-L6, M3, M5, the stylesheet, the e2e looks.
- C2: cookie fields carry their length (`hosted/fields.go`), so a cookie from before counts as none; a secret is
  looked up or kept only in the shape `access.IsLink` knows; an invite is acted on only under its own id. There are
  no share links yet: they get the shape with `access.NewLink`.

## Fix round, step B
- `static/hosted.css` is the service's alone: linked under `.Hosted`, listed by neither, a 404 on an install.
- The menu of organizations is a card over the menu; `static/start.js` closes it on a click or focus outside.
- A kind of notice is shown by one rule, `handler.ShownAs`; the naming page follows the kind of what it is told.
  No test asks for that yet. The invite page's one notice is of the error kind.
- The drawing's differences above about the menu, the initials, the two answers and the stylesheet are closed.
- From the pictures (L7, L8): an address is one line, else two broken before its "@" (`breakBeforeAt`); "Save"
  stands under the role; below 896 px of content the box of roles goes under the table; the menu's shadow is
  `--shadow-sm`, as the side column cuts what leaves it. An address that fits only without "you" breaks too.

## The merge of agents (T11)
- Somebody in no organization is answered by "Name your organization", for an app's question too; T11's own page
  for that is gone.
- The question is kept in a sealed cookie (`internal/hosted/question.go`) when somebody signed out or with an ended
  session asks, and by the naming page for somebody in none. `Accounts.Onward` leads to it once: after a first
  organization, after joining, and after a sign-in that names no page. It is forgotten when it is shown.
- A button pressed twice (M6): `internal/hosted/pressed.go` keeps what was done once (account links, invites, a
  newly named organization), in memory. A link or an invite notes its use before the write and looks for the note
  only once it is found gone, with no lock: no request of one person waits on another's. Only naming an
  organization waits its turn (`inTurn`, a lock of that person's own key, over the database's work alone).
- One of each: `handler.MoreBox` (with `agentsBox` on it), `hosted.ownersOf`, `handler.NamedInWords`.

## For T12, T13 and T14
- T12: a box of what a plan does not have or what is full is `handler.MoreBox`; "Ask us for more" is on it where a
  contact is given, and whoever may not change the plan is told whom to ask (`ownersOf`, `agentsBox`). A full
  organization already says so on the members' and the new organization's pages. A page only the service has takes
  its rules from `static/hosted.css`, which holds tokens alone, and joins the lists of `e2e/support/hosted.ts`.
- T13: a leaver is noted with every address they had (`former_emails`, `leavers`); the nightly round calls
  `hosted.SettleLeavers` inside `orgs.Use`. What waits in the program's memory (an invite that could not be sent, a
  used link) is gone after a restart.
- T14: an email of the service is `written` in `internal/hosted/letters.go`, sent by `Accounts.mail` inside
  `Work.Go`; a name or address a person typed is set apart (`handler.Isolate`, `handler.Words`); owners are
  `ownersOf`.

