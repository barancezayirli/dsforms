# T2 · tests, hand-off to the build

101 tests in 6 files. 93 are red, 8 are green because they hold today (each seen red by breaking the line it covers in a throwaway copy). All 101 passed three times in a row against a throwaway build, so they can be made green.

| File | Holds |
|---|---|
| `e2e/start.spec.ts` | start and stop of one program, with a small script in its place (T2-AC1) |
| `e2e/command.spec.ts` | `make e2e` and `make e2e-changed` in a copy of the checkout (T2-AC1) |
| `e2e/helpers.spec.ts` | `signIn`, `seed`, `expectNoSidewaysScroll`, `expectAccessible` |
| `e2e/pages.spec.ts` | every page on the list, and that the list has every page `main.go` registers (T2-AC3) |
| `e2e/watch.spec.ts` | runs `support/probes/watch.probe.ts` and reads which failed and why (T2-AC3) |
| `e2e/workflow.spec.ts` | reads `test.yml` (T2-AC2) |

## To build

- Stubs: `support/app.ts` (`startApp`), `support/seed.ts`, `support/signin.ts`, `support/expect.ts`, and `app`, `emptyApp`, `seeded` in `support/test.ts`. Filling one needs its `Test change: <path>: fills the stub` line.
- The watching has no stub: it goes in `support/test.ts`. It must see a second tab and a `browser.newContext()` too; `browser.on('context')` gives both. Chromium also writes "Failed to load resource" to the console for the page's own 404, so files are read from `response` and `requestfailed`, not from the console.
- Building the program: once per run, in a new temporary folder (`globalSetup` works). Never a fixed path: two checkouts would share it. It also goes in `playwright.config.ts`, with a `Test change:` line.
- `make e2e` and `make e2e-changed` take `E2E_ARGS`, passed on to Playwright, and must be `.PHONY`: a folder is called `e2e`, so without it make says "nothing to be done" and passes.
- `make e2e` installs what a clean checkout lacks (`npm ci`, `playwright install chromium`). `e2e-changed` must not run Playwright with no file when the scope is `none` (that runs everything), and must fail when `wf e2e-scope` does.
- `.claude/workflow.conf`, `e2e_all`: `probes.config.ts` must count as shared, for example `[a-z]+\.config\.ts$`.
- `test.yml`: `feature/**` for pushes, no branch filter for pull requests, a second job with `make e2e`.
- `startApp` listens on `127.0.0.1:<port>` and asks first whether something answers there: on macOS a copy on `:<port>` and one on `127.0.0.1:<port>` can both start. It sends that other copy no request.
- `seed` needs `RATE_BURST` high, and `MCP_ENABLED`, `MCP_ALLOW_INSECURE`, `MCP_OAUTH` on for the consent page. Nothing of the person's shell is passed on.

## Decided

- The list is `e2e/support/pages.ts` (the brief); the design and the epic still say `e2e/pages.ts`.
- `yaml` 2.9.1 is a third package of `e2e/`, to read `test.yml`. No Go dependency.
- The 500 page is not on the list: no address leads to it.
- "Every pull request" is read as written: also one into a phase branch.
- Added cases: Ctrl-C; every port taken; a program that never answers; a second tab and a second person; a rejected promise; a frame; a cut connection; a failing test that also has a page error; a wrong `BASE`.

Not done: no type check of the TypeScript, no gate run.
