# T2 · decisions
- The list of pages is `e2e/support/pages.ts`; the design and the epic now say so (lead, 2026-12-21)
- `yaml` is a third package of `e2e/`, to read the GitHub workflow in a test; it never ships (lead, 2026-12-21)
- "Every pull request" includes one into a phase branch (lead, 2026-12-21)
- The "something went wrong" page is not on the list: no address leads to it (lead, 2026-12-21)

## Review (Sonnet, 8c713ef..86f88e1): all accepted (lead, 2026-12-21)
- Critical A1: a test marked "only" passes the local gates → fail everywhere
- A2: a page's own error status passes unseen → it fails unless the test names it
- A3: a change to the Makefile or the GitHub workflow alone runs no browser test → it does
- A4: the guard on imports reads only the top folder → subfolders too
- A5: a browser context made before the tests is not watched → watched, or refused
- A6: no .dockerignore, so a local image build copies the test tools → added
- Outside the range: a change in the store or the spam check runs no browser test → it does
- Lead: the Makefile's list of targets lost a space → fixed
- Accepted as it is: another program could take the port in the moment between the check and the start; ports are random, and a test for it costs more than it is worth (lead, 2026-12-21)
- The evidence check named one case without a test, "a page is watched although its test asks for nothing"; it has one: none of the pages in `e2e/support/probes/watch.probe.ts` asks for a check, and a guard keeps every spec on the watched `test` (lead, 2026-12-21)
