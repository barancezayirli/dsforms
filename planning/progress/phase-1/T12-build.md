# T12 · build stage

Commit: 65c12ed. Base: 3a961ad (tests). No test edited.

Passes: `go test ./...` but `TestTheQuarantineHasTheButtonsTheGuideNames` (red until T11);
`T12-docker.sh` (every check, 89); gates 1 to 4 (test-check, self-test, fmt, lint); `make e2e-changed`
(no page changed, so no browser test).
Gate: ends at step 5 on that one test (T12-gate.out).

Done: docker-publish.yml (two names written out, one build, a first step that fails on anything but a
`v*` tag, tried by hand on main, a tag v2.0.0 and a tag `nightly`), docs/upgrading.md, README,
docs/deployment.md (`/mcp` proxy lines, no unpullable version), docs/index.html, the release skill §6,
internal/oldname/kept.go.

Decisions:
- The guide gives the backup command for Compose twice: plain, and with `-e BACKUP_LOCAL_DIR` for an
  install that never set it.
- It has `docker inspect` lines before `docker rm`: options and a differently named volume would be lost.
- A pinned version on the deployment page is described, not written: no numbered `formward` image exists yet.

Left for T11: merge it first. The guide's table of old and new buttons is the words of GRD-D8.
Left for later: the guide speaks of the new look and the new emails (T9, T10, T11); read it once when all
are merged. Not checked: a proxy on real nginx or Caddy (the test reads the settings), a real release run.
