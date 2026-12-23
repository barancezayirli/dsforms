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
- Red and A's, waiting for the test author: `letters_test.go` for the four letters of an account (the tests of
  `hosted_signup_test.go`, `hosted_reset_test.go` and `hosted_address_test.go` ask for their words unbroken), and
  `tabs_test.go:165`, whose sentence has an element around the email.
- C2 of the brief is not built: its tests come first.
