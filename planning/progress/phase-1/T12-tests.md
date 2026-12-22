# T12 · tests stage

Commits: the two with `Tests: T12` on `phase-1/t12-guide`. Stub: `docs/upgrading.md`, its title alone.

| Item | Test | Now |
|---|---|---|
| R7, AC13, D11 | `release_test.go` `TestAReleaseHasBothNames`: names, one build, a refusal fails the run, the version in the program; by tag and by hand; before and after the repository's rename | red |
| R7 | `internal/oldname` `TestNothingWaitsForATaskThatIsDone`: the five entries kept until T12 are gone | red |
| R9, D4 to D8, D11 to D13, D15 | `upgrading_test.go` `TestTheGuideNamesWhatAPersonNotices`; subjects, the backup's name and the token's start are asked of the app | red |
| D8, the app's side | `TestTheQuarantineHasTheButtonsTheGuideNames` | red until T11 |
| AC15, R9 | `TestTheGuideServesEveryInstall`, `TestWhatTheGuideSaysToType` (runs the commands), `TestTheGuideSaysHowToGoBack` | red |
| R9 | `TestEveryImageAndVersionTheGuidesNameExists`, `links_test.go` `TestLinksBetweenOurPagesLeadSomewhere` | red |
| R9, the proxy | `proxy_test.go` `TestTheProxySettingsOfTheGuidesReachMCP`: every proxy setting on our pages, against the program | red |
| D11 | `TestTheGuidePromisesNothingUndecided` | red |
| AC15, R9 by hand | `T12-docker.sh [<commit> [<guide>]]`, 1 to 3 minutes. **The lead runs it before the merge, and again for the QA round** | red |
| Review: G1, G2 | `upgrading_steps_test.go`: `TestNoStepOfTheGuideLosesTheData` walks forward, back before and after the old one is removed, and forward again; `TestTheNewContainerGetsTheOldOnesOptions` | red |
| Review: G3 to G6, G9 | `TestTheGuideWarnsWhereDataWouldBeLost`, one case per sentence; `TestTheGuideServesEveryInstall`, `TestTheGuideSaysHowToGoBack`, `TestWhatTheGuideSaysToType` changed to the new steps | red |
| Review: G7, S4 | `TestTheReleaseChecksWhatEveryoneCanPull`; `TestAReleaseHasBothNames` with `v3.0.0-rc.1` | red |

Tried on a throwaway copy with a draft guide: all green, the script too (340 checks). 33 breaks of the draft, a sentence or a line each,
turned a test red; the script failed each of three wrong guides (no copy outside, the volume by hand, options lost).

**For the second build**
- One container, forward, below the "docker run" heading: blocks that write `formward.env`, create, stop and start; then prose to sign in and look for the messages; then a block of its own with `docker rm` and `rm formward.env`.
- Back, below "One container" in "Go back": first the blocks that start the old one again (no create or inspect in them), look, remove the new one; then the blocks that make it anew with `--volumes-from` and `dsforms:1.1.0`, look, remove.
- Each way ends with one container, named `dsforms`, that starts with the computer. The other gets `docker update --restart no` before the stop.
- `on-failure:5` needs `{{if eq .HostConfig.RestartPolicy.Name "on-failure"}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}}` after the name. `docker create … $(docker inspect -f '…' dsforms-old) …` needs no pasting; a variable would be one word in zsh.
- S4: the workflow's `type=raw,value=latest` goes; the action adds "latest" itself for a real version.

**For the builder**
- Headings of the guide, any wording with these words: "copy"; "docker run"; "Compose" and "image"; "source"; "go back" or "going back". The script and the tests find the sections by them. Commands go in `bash` blocks.
- In a container use `./dsforms`: 1.1.0 and 1.3.0 have no `./formward`. Few have set `BACKUP_LOCAL_DIR`; `docker exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup create` works in 1.1.0.
- 1.1.1 to 1.3.0 never had an image (ghcr.io, 2026-12-22): the way back is the image `dsforms:1.1.0`, or `git checkout v1.3.0`.
- `docs/deployment.md` names `dsforms:1.2.3`, which nobody can pull, and both its proxy examples give 403 on `/mcp` when the app runs on the same computer without a container. nginx: a `location /mcp` with `proxy_set_header Host $proxy_host;`. Caddy: `reverse_proxy /mcp localhost:8080 { header_up Host {upstream_hostport} }` before the other.
- The workflow is read by a small YAML reader in `yaml_test.go`: no dependency has one. A form it does not know fails with "this test does not know". It knows the metadata action, `github.repository_owner` and names written out.
- `.claude/skills/release` §6: check both names, `docker buildx imagetools inspect ghcr.io/barancezayirli/<name>:<version> --format '{{.Manifest.Digest}}'`, the same digest twice.

**Questions, with my pick**
1. Started by hand on an older tag, the workflow moves "latest" back. As today. Pick: leave it; the release skill says to start it on the newest tag.
2. If T12 merges before T11, `TestTheQuarantineHasTheButtonsTheGuideNames` is red. Pick: merge T11 first, as the waves say.
