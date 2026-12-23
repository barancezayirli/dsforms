---
name: release
description: Use when the owner says "/release", "prepare the release", or when every phase of planning/build-plan.md is ticked. Checks the whole release branch once, thoroughly, and opens the pull request to main. Never merges it.
---

# /release

`release/formward` holds everything. This is the one place the strictest checks run, and the last before users get it. You are the lead, as in `run-epic`: you write no source, and fixes go through its §1.

**Merging the pull request publishes.** `auto-tag.yml` turns the merge into a version tag, a changelog and a Docker image tagged `latest`, which self-hosters pull. The maintainer merges, and nobody else.

## 0. Ready?

Every phase in `planning/build-plan.md` is ticked, or the owner has said which ones wait. Merge `main` into `release/formward` so the urgent fixes are in. The range below is `main...release/formward`.

## 1. Everything runs

In the background, each to a file, on one commit:

- `run-gates.sh --wait --full --since "$(git merge-base main release/formward)"`;
- `make cover`: 90% for a sensitive package, 80% elsewhere. A package under it gets tests for behaviour nobody checked;
- the browser tests in Chromium, WebKit and Firefox;
- `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`.

## 2. Six reviews and a security review

One message, read-only: six `reviewer`s, one `Aspect:` each (`code`, `errors`, `tests`, `types`, `comments`, `simplify`), all with `model: opus` and `Sensitive: yes`, over the whole range; the two `auditor` passes of `phase-end.md` §2; and the `security-review` skill over the range. A large range is split by package, never sampled.

Every finding is decided as in `phase-end.md` §3: fixed, or put to the owner. A security weakness is never written into this repository before its fix is released.

## 3. An existing install upgrades

This matters most: self-hosters update by pulling an image.

1. Start the last released version with a database that has forms, messages, held messages, rules, users and tokens in it.
2. Stop it, start the release on the same data, and check that everything is there and works, with no new required setting.
3. Post to a form address created before the upgrade; connect an MCP client with a token made before it; restore a backup made before it.
4. Look for anything about plans, billing or organizations. There must be none.

Then the QA round (`AGENTS.md` §2) on that upgraded install, and once on the hosted version.

## 4. What users read

`README.md`, `docs/` and `SECURITY.md` say what the release does, and what an upgrader must know is in the pull request's text. The pictures in `docs/screenshots/` are taken again, 1280 by 800, from the release with its version set and made-up data.

## 5. The pull request

When nothing is open, and with the owner's go to push: a **draft** pull request from `release/formward` to `main`, titled `feat!: <what changed, in one line>`. The `!` makes it a major version. Its body: what is new, what a self-hoster must do to upgrade (ideally nothing), how it was checked, and the phases' reports.

Report to the owner: the checks and their results, what could not be checked, the open questions, and that merging publishes the version. Then stop.

## 6. After the merge

Check that the tag, the changelog and the image exist. The package `formward` is new and may start private: the owner makes it public in the package's settings on GitHub. Only then check both names the way a stranger does, signed out. The image has two names, and both must show the same digest:

```bash
docker logout ghcr.io
docker buildx imagetools inspect ghcr.io/barancezayirli/formward:<version> --format '{{.Manifest.Digest}}'
docker buildx imagetools inspect ghcr.io/barancezayirli/dsforms:<version> --format '{{.Manifest.Digest}}'
```

If the image workflow did not start by itself, start it by hand **on the newest tag**: an older one would move `latest` back, and on a branch it stops at once. Then tick the build plan, and move the board. Deploying the hosted version is the owner's.
