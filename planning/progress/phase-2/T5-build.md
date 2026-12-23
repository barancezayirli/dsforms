# T5 · build stage

Built: `internal/orgs`, `hosted.go`, `internal/config/hosted.go`, `service/last.go` (column `members.used`),
`underway.Work.Part` and `Idle`, `store.OpenWorkThere`. `routes()` is made for each open organization.

## Decisions

- `serverDeps.people` (nil on an install) is the flag of the hosted service. `appRoutes` (`routes.go:287`) is
  the one table of the app; the door registers it too, with its own sign-in gate and no page handlers.
- `members` (`hosted.go:253`) sends a signed-in request to its organization only after `Role`. The sign-in
  and sign-out below `/o/{org}` are the door's, for everybody.
- Settings are read in `internal/config/hosted.go`: `docs/` says nothing about them.
- A "405" below `/o/{org}` lists its methods in one order; the router's own order is by chance.
- On hosted: no Users, Backups, account page or database card (`PageData.Hosted`); MCP OAuth is left out;
  MCP tools are built at an organization's first agent request.

## Where later pages and calls go

- A page of the whole service (sign-up, verify, reset, organizations): in the door's router in `newDoor`
  (`hosted.go:108`), beside `/success`, from `internal/hosted`. It gets `h.signIns.Base`, whose root is "".
- A page of one organization: `ready` (`hosted.go:173`) builds `serverDeps`; register in `appRoutes` under
  `if hosted`. A menu link: `{{if .Hosted}}` in `base.html`, trimmed so that an install's bytes stay.
- `orgs.Use(ctx, id, fn)` is the only way to a database, `Make(id)` after `CreateOrganization` (again after a
  crash), `Each(ctx, fn)` for a nightly round.

## Left for later tasks

- T6 (last): `webhook.NewSender()` in `serveHosted` is not the guarded one yet; `cfg.Hosted.Own` is ready.
- T8: the role is read at `members`; put it on the request there. The menu shows no role on hosted.
- T9: somebody in no organization gets "not found" after signing in.
- T10: a form or waitlist made on hosted needs `AddAddress` first, a deleted one `AddressGone`: until then
  one made through the pages takes no visitor.
- T10/T13: nothing on hosted deletes held messages yet, while the quarantine page states the days.
- T13: a closed organization's due emails wait until somebody opens it.

## Holding up nobody

A write takes its turn, then a connection (`dbconn.Queued`). `underway.Latest` is "written later, newest wins".

## Checks

`T2-same.go 4bc36a6 HEAD`: 1487 answers, 0 not the same. Open, both in tests: three tests play a second window
on the program's own pool, and take 30 s (`anotherWindow` fixes them); `pages.spec.ts` shows no hosted words.
