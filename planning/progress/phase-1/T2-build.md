# T2 · build, hand-off

Commit 91219b6. `make e2e`: 101 passed, about 22 s in Playwright on a busy computer (install check and build come on top).

## Fix round 1

All 114 tests pass. `forbidOnly` is on everywhere; a page's own 400 or more fails unless `allowStatus` names it; the
watching is an automatic worker fixture (`watching`, `support/test.ts`), drained by `watched` after each test;
`e2e_all`, `e2e_reach`, `.PHONY`, the `expectAccessible` comment and a new `.dockerignore`. One `docker build` passed
with its VERSION argument in the binary; `.dockerignore` was checked on made-up files, and the images removed.

## Open

- `wf test-check` lists `e2e/support/test.ts`: the test author accepts or restores it.
- `test.yml` has not run on GitHub.

## Decided

- Start: `e2e/support/build.ts` is Playwright's `globalSetup`; the binary is in a new temporary folder per run, passed to
  workers as `E2E_BINARY`.
- `startApp` connects to the port before using it and sends nothing. Between that and the program binding it, another
  program could take the port; not guarded (a random port each time).
- What goes wrong before a test, in a `beforeAll` or a worker fixture, fails the first test that ends after it.
- Left out: `net::ERR_ABORTED` and Chromium's "Failed to load resource" console line.
- `expectAccessible` runs the WCAG 2.0, 2.1 and 2.2 A and AA rules of axe.
- `make e2e` runs `npm ci` only when `node_modules` is older than the lock file.
- TypeScript: checked once with `tsc --strict` (clean), with `typescript` and `@types/node` installed outside the
  repository; no dependency added.
- No screenshots and no `ui-checker`: the task builds no screen.
