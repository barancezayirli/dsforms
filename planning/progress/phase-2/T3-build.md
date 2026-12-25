# T3 · build stage

Built: `internal/service`, `plan` and `org` in `internal/cli/hosted.go`, `access/shared.go`, `dbconn/kind.go`.
`service` is in `sensitive=` and AGENTS.md §3, §5, §8.

## Tables of service.db (`service/schema.go`)

- `access.Tables`, with `organization_id` on `api_tokens`, `oauth_auth_codes`, `oauth_grants` (`access.MigrateShared`);
  a unique index on the email, capitals A to Z alike.
- `terms_accepted`, `email_links` (one for each account and purpose; used is deleted), `invites` (one for each address).
- `plans` (`first`, one at most), `organizations` (`as_made`: made on the first plan and given no other), `members`,
  `addresses` (`gone`), `exceptions` (NULL is the plan's), `usage` (month, accepted, held).
- Triggers keep: the last owner, one free organization, who may invite, a token only for a member, what ends with a person.

## Beyond the tests' note

- `token create` with a blank name is refused on an install too (the test of `ac5298e`).
- Names, emails and ids are stored as given. No list of the main database has a limit: the interface takes none.

## For later tasks

- T5: `service.Open(dir)`; `m.Work`; `m.CreateAccount` (read the address with `sender.ReadAddress` first: a blank
  around it makes another account), `GetUserByUsername`, `CheckPassword`, `CreateSession`, `MembershipsOf`, `Role` at
  each request, `m.For(org)` where an install has `Store.Accounts`, `OrganizationOfToken` for a bearer token.
  `ExchangeAuthCode` and `RefreshGrant` work on `m` itself; the grant keeps the code's organization.
- T7: `CreateLink`, `LookAtLink`, `UseLink` (grows to do its effect in the same write), `AcceptedTerms`.
- T9: `CreateInvite`, `Invites`, `LookAtInvite`, `Join`, `TakeBackInvite`, `SetRole`, `RemoveMember`: none asks who
  does it but `CreateInvite`, and none asks a limit; T9 and T10 put that in the same write.
- T10: `InForce`, `Usage`, `CopyTally`, `Tally`, `AddAddress` (before the form is made), `AddressGone`.
- T11, T13: `cli/hosted.go`, the case `user`, `token`, `backup`, refuses them; their hosted forms go there.
- T14: for which limit an email went out is not kept yet: a column or table beside `usage`.
