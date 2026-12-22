# T2 · build, hand-off

Commit 91219b6. `make e2e`: 101 passed, about 22 s in Playwright on a busy computer (install check and build come on top).

## Open

- `run-gates.sh --wait` stops at gate 1, `wf test-check`: it lists the six files of the `Tests:` commit that the build
  changed (`e2e/support/{app,seed,signin,expect,test}.ts`, `e2e/playwright.config.ts`). The test author accepts or
  restores them (testing.md §7). The other gates were run by hand, into the same log.
- `test.yml` has not run on GitHub.
- No decision record on this branch: it is `planning/decisions/0001-…` on `feature/phase-1`.

## Decided

- Start: `e2e/support/build.ts` is Playwright's `globalSetup`; the binary is in a new temporary folder per run, passed to
  workers as `E2E_BINARY`.
- `startApp` connects to the port before using it and sends nothing. Between that and the program binding it, another
  program could take the port; not guarded (a random port each time).
- Watching: `watched`, an automatic fixture in `support/test.ts`, on every context made during a test (`browser.on`).
  A context made in a worker fixture or `beforeAll` is not watched.
- Left out: any status from the page's own main-frame document, `net::ERR_ABORTED`, and Chromium's
  "Failed to load resource" console line.
- `expectAccessible` runs the WCAG 2.0, 2.1 and 2.2 A and AA rules of axe.
- `make e2e` runs `npm ci` only when `node_modules` is older than the lock file.
- TypeScript: checked once with `tsc --strict` (clean), with `typescript` and `@types/node` installed outside the
  repository; no dependency added.
- No screenshots and no `ui-checker`: the task builds no screen.
