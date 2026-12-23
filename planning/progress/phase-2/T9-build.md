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
