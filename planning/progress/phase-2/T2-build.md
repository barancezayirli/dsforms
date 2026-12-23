# T2 · build stage

Code: `77b5cc9`. Every page, redirect, notice and email link goes through `Root`.

## Decisions

- On hosted the app's routes are mounted with `r.Route(d.root, app)`; an install groups the same `app`, so its route table is unchanged. `/success`, `/static`, `/f`, `/w`, `/mcp`, `/oauth` and `/healthz` stay outside (`routes.go`).
- Signatures that take the root, so that a caller can't leave it out: `auth.RequireAuth`, `flash.Set`/`Get`/`Take`, `handler.ErrorPage`, `handler.ReadableForm`, `newRouter`. The tests' calls changed, and nothing else in them.
- A handler leaves a notice with `Base.tell`. Its cookie's path is the root, `/` on an install.
- `urlsafe.Within` holds `next` after signing in to the organization; `/oauth/authorize` is let through. An install judges `next` as before.

## The proof for an install

`go run planning/progress/phase-2/T2-same.go 479bdf5 77b5cc9`: 0, 1493 answers compared.
With `?x=1` added to the redirect after "mark all read" (a commit made beside the branch): 1, 24 not the same.

It does not compare: ids, tokens, sessions and times the program makes up; the size of the data file; the `Date` header; the `?v=` of a script or stylesheet (their content is no difference); the daily email, which its tests hold to the whole address.

## Left

- Nothing sets `mail.Mailer.Root` or `serverDeps.root` outside tests: the front door does (T5), and adds the browser tests with two organizations.

## Gate

`run-gates.sh` stops at `test-check`, which lists the changed tests for their author (T1's, and this task's calls). By hand on `77b5cc9`, base `7cad40b`: self-test, fmt-check, lint, test-changed and docs passed; `make e2e`, all 726 passed.
