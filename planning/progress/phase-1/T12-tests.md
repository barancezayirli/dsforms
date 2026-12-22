# T12 · tests stage

Commit: the one with `Tests: T12` on `phase-1/t12-guide`. Stub: `docs/upgrading.md`, its title alone.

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
| AC15, R9 by hand | `T12-docker.sh [<commit> [<guide>]]`, 30 s | needs the guide |

Tried on a throwaway build with a draft guide: all green but T11's, the script too (89 checks). 41 breaks of the guide, the pages, the
app and the workflow each turned a test red; of four wrong guides the script failed two on what then happened, and two because a block it needs was gone.
`TestTheYAMLReader`, `TestAReleaseThatIsWrongIsSeen`, `TestTheChecksOfTheGuideSeeAMistake`, `TestADeadLinkIsSeen` and
`TestTheHostNameAProxySends` test the readers themselves, and are green.

**For the builder**
- Headings of the guide, any wording with these words: "copy"; "docker run"; "Compose" and "image"; "source"; "go back" or "going back". The script and the tests find the sections by them. Commands go in `bash` blocks.
- In a container use `./dsforms`: 1.1.0 and 1.3.0 have no `./formward`. A container started with the README's command has no `BACKUP_LOCAL_DIR`; `docker exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup create` works in 1.1.0.
- 1.1.1 to 1.3.0 never had an image (ghcr.io, 2026-12-22): the way back is the image `dsforms:1.1.0`, or `git checkout v1.3.0`.
- `docs/deployment.md` names `dsforms:1.2.3`, which nobody can pull, and both its proxy examples give 403 on `/mcp` when the app runs on the same computer without a container. nginx: a `location /mcp` with `proxy_set_header Host $proxy_host;`. Caddy: `reverse_proxy /mcp localhost:8080 { header_up Host {upstream_hostport} }` before the other.
- `internal/oldname/kept.go`: remove the five `Until: "T12"` entries, and add what the guide and the workflow keep, one phrase each; the test refuses `Everything` for the guide.
- The workflow is read by a small YAML reader in `yaml_test.go`: no dependency has one. A form it does not know fails with "this test does not know". It knows the metadata action, `github.repository_owner` and names written out.
- `.claude/skills/release` §6: check both names, `docker buildx imagetools inspect ghcr.io/barancezayirli/<name>:<version> --format '{{.Manifest.Digest}}'`, the same digest twice. No test holds this.

`docker-parts.sh` has what `T6-docker.sh` and `T12-docker.sh` share; T6's still passes (39 checks).

**Questions, with my pick**
1. Started by hand on a branch, the workflow publishes "latest" without a version, and by hand on an older tag it moves "latest" back. As today. Pick: leave it, and say in the release skill to start it on the newest tag.
2. If T12 merges before T11, `TestTheQuarantineHasTheButtonsTheGuideNames` is red. Pick: merge T11 first, as the waves say.
