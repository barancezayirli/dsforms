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

## Fix round

Commits: 2e636c3 (merge of feature/phase-1), 937671d. No test edited.

Passes: `go test ./...` but `TestTheQuarantineHasTheButtonsTheGuideNames` (until T11); fmt-check, lint;
`T12-docker.sh` (every check, 340); `make e2e-changed` (no page changed). Gate: ends at step 5 on that one test
(T12-gate2.out).

**The lead runs `T12-docker.sh` before the merge, and again for the QA round (G8).**

Done: G1 to G10 with P1 to P6. The guide is new for one container and the ways back; `type=raw,value=latest`
left the workflow; the release skill makes `formward` public and looks signed out.

Decisions:
- Going back before the old one is removed reads its restart rule from the new container, not a fixed word.
- The guide is 252 lines, over "about 220": the Compose and source ways are already short, the length is the
  four one-container ways.

Not tried: an IPv6 port binding, a second network, the old `docker-compose`, real nginx or Caddy.

## Last round (second look)

Commit: 4b2b7c9, on 9315569. No test edited.

Passes: `go test ./...`; `T12-docker.sh` (every check, 388); gates 1 to 4; `make e2e-changed` (no page changed).
Gate: step 5 fails on the time limit only, twice, at load 35 to 95 (T12-gate3.out). Not pushed: the gate is not green.

Left, for the test author: `TestAStepThatLosesTheDataIsSeen` is slow by itself (59 s with the build, alone
under -race, on a busy machine) and needs the `TestSlow_` mark or less work. T11's
`TestTheQuarantineIsNeverFalseWhicheverQueryFails` took 10 to 11 s alone.

Done: R1 to R6, Q1 to Q3, V1 to V3; the guide is 259 lines (V3 allows it).
