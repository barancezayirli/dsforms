# T5 · tests stage

The commit with `Tests: T5`. Stubs: `internal/orgs`, `internal/service/last.go`, `internal/config/hosted.go`, `hosted.go` (`newDoor`). All tests passed against a rough build outside the repository, and were seen to fail with some 30 lines of it broken.

| Item | Tests (root unless named) |
|---|---|
| AC9, E1 | `hosted_way_in_test.go`: one 404 for not there, not in, odd ids, nothing opened; removed is out at the next request; every address and id of another. `hosted_agents_test.go`: every tool |
| AC10 | `hosted_way_in_test.go`: old links, nothing done at an old address, every page stays in its own; `hosted_visitors_test.go`: links in emails; `e2e/hosted.spec.ts`: two tabs |
| AC19, AC29 | `hosted_visitors_test.go`: a visitor's answer compared with an install's; `hosted_accounts_test.go`: what is an install's is absent, and the reverse |
| AC30, E12 | `internal/orgs`: opened once, limits, idle, busy, closing, ready; a waitlist email goes on while nobody looks |
| E13 | `hosted_stop_test.go`, `internal/orgs/closing_test.go` |
| E15 | `hosted_trouble_test.go`, `internal/orgs/trouble_test.go`; `service/failing_test.go` |
| R2, settings | `service/last_test.go`; `config/hosted_test.go`; `hosted_start_test.go` (the built program) |

## For the build

- The guards that are there hold `hosted.go` too, and need no change: the root comes from `urlsafe.Root(id)`, never `"/o/"+id`; each `handler.Base` is given a `Root` and a `Nav`; whatever goes on in the background goes through `underway` (`Work.Go`, `Work.Every`), also in `internal/orgs`; the routes of visitors are spelled as in `routes.go`, or `e2e/no-script.spec.ts` misses them on its list.
- `internal/orgs/` and `hosted.go` go into `sensitive=` of `.claude/workflow.conf` and into AGENTS.md §3; one layout test is red until then.
- The work of an organization counts in that of the service (`Wait`, `Stop`, `GivenUp`, `AtStop`), and says by itself whether it is busy: a database with work under way is not closed.
- `routes()` needs a flag of its own for the hosted service: `root != ""` is not it, `root_test.go` has a root on an install. The menu, the card of the database and the links to accounts go by that flag.
- `Use` never makes a database: one that is missing or empty is trouble. `Make` can be called again.
- The organization used last: a column of the members, since a new table needs a judgement in `internal/service`. It is written only when it changes.
- Wrong passwords are counted once for the whole service. Wrong tokens never shut out a good one from the same address.
- `main.go` branches on `cfg.Hosted.Dir`; `newDoor` takes everything it needs, `serveHosted` is the builder's.

## For later tasks

- Browser tests: `import { test, expect } from './support/hosted.ts'`. `test.use({ holds })` says who and what is there, `limits` what the plan allows; `browserOf(email)` is signed in, `hosted.at('Acme', '/admin')` an address. `e2e/support/hostedfolder` makes the folder; what a task adds to the data goes there.
- Go tests: `theService(t, change)` in `hosted_test.go`.
- T6: `cfg.Hosted.Own` holds the service's own addresses, checked at the start.
- T7: `/admin/account` is absent on the hosted service until then. T8: whoever is in no organization gets a 404 at an old link.
- T9: when a program dies between `CreateOrganization` and `Make`, `Make` has to be done again. T10: a form that is made needs `AddAddress`.
- T11: `/oauth` is not answered yet. T13: tries that are due again in a closed organization wait until it is opened.
