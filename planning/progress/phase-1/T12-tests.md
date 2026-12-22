# T12 · tests stage

Commits: the three with `Tests: T12` on `phase-1/t12-guide`. Stub: `docs/upgrading.md`, its title alone.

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
| AC15, R9 by hand | `T12-docker.sh [<commit> [<guide>]]`, needs go, about ten minutes. **The lead runs it before the merge, and again for the QA round** | red |
| Review: G1, G2 | `upgrading_steps_test.go`: `TestNoStepOfTheGuideLosesTheData` walks forward, back before and after the old one is removed, and forward again; `TestTheNewContainerGetsTheOldOnesOptions` | red |
| Review: G3 to G6, G9 | `TestTheGuideWarnsWhereDataWouldBeLost`, one case per sentence; `TestTheGuideServesEveryInstall`, `TestTheGuideSaysHowToGoBack`, `TestWhatTheGuideSaysToType` changed to the new steps | red |
| Review: G7, S4 | `TestTheReleaseChecksWhatEveryoneCanPull`; `TestAReleaseHasBothNames` with `v3.0.0-rc.1` | red |

Tried on a throwaway copy with a draft guide: all green, the script too (340 checks). 33 breaks of the draft, a sentence or a line each,
turned a test red; the script failed each of three wrong guides (no copy outside, the volume by hand, options lost).

**Second look, R1 to R6, Q1 to Q3** (third `Tests: T12` commit)
- `upgrading_steps_test.go` is now a reader who types line by line and does what the guide says after an error, once at every line, for a container named `dsforms` and one named `web`, with and without `--rm`, and with Compose. `T12-docker.sh` types the same lines on real containers, from the plans that test writes (`T12_PLANS=<folder>`).
- Going back is one way for everybody: `docker ps -a`; without a `dsforms-old`, a block makes it again (`inspect > formward.env`, `docker create --name dsforms-old --volumes-from dsforms …:1.1.0`); then one block: `update --restart <rule of dsforms> dsforms-old`, `stop dsforms`, `rename dsforms dsforms-new`, `rename dsforms-old dsforms`, `start dsforms`, `update --restart no dsforms-new`. In this order the wrong block fails at once, and typing it again keeps the restart rule.
- Its way out after an error: `docker rename dsforms dsforms-old`, `docker rename dsforms-new dsforms` (either may fail), and the block again.
- Below each block that changes something a paragraph with the word "error" says "again" or "go back". Its `docker rename dsforms…` lines are the undo. Lines that only remove follow the rule at the top.
- Another name: `docker rename web dsforms` before the copy and at the start of going back; `docker rename dsforms web` at both ends.
- The old `docker-compose` 1.29.2 stops the app at `up` and fails (`ContainerConfig`, Docker 29). `docker-compose down` first works; all else in the guide does too.

**For the builder**
- Headings of the guide, any wording with these words: "copy"; "docker run"; "Compose" and "image"; "source"; "go back" or "going back". The script and the tests find the sections by them. Commands go in `bash` blocks.
- 1.1.1 to 1.3.0 never had an image (ghcr.io, 2026-12-22): the way back is the image `dsforms:1.1.0`, or `git checkout v1.3.0`.
- The workflow is read by a small YAML reader in `yaml_test.go`: no dependency has one. A form it does not know fails with "this test does not know". It knows the metadata action, `github.repository_owner` and names written out.
- `.claude/skills/release` §6: check both names, `docker buildx imagetools inspect ghcr.io/barancezayirli/<name>:<version> --format '{{.Manifest.Digest}}'`, the same digest twice.

**Questions, with my pick**
1. Started by hand on an older tag, the workflow moves "latest" back. As today. Pick: leave it; the release skill says to start it on the newest tag.
2. If T12 merges before T11, `TestTheQuarantineHasTheButtonsTheGuideNames` is red. Pick: merge T11 first, as the waves say.
