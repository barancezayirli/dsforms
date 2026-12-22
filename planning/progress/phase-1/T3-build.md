# T3 · build stage

Commits: `0f9b926` (module path, by the command in its message) and the one this note is in (the words). Every Go test passes.

## What reads a token's prefix

- Nothing checks it. A token is looked up by the hash of the whole value, so old ones match.
- It is only written: `newSecret` at `internal/store/apitokens.go:184` and `internal/store/oauth.go:372`.
- The tokens page shows and masks nothing by prefix.
- Guides show `fwd_…` at `docs/mcp.md` and `docs/index.html` (client set-up). No secret-scanning rule or text names a prefix.

## Kept

`internal/oldname/kept.go` is unchanged: no entry added, none removed. Each entry still matches, and carries its reason and task.

## Also changed, worth knowing

- `make build` writes `./formward`; `.gitignore` follows. The image's program stays `dsforms` until T6. An old `./dsforms` build in a checkout now shows as untracked.
- The consent signature's label (`internal/oauth/authorize.go:108`) changed with the name: a consent screen left open across the upgrade is refused once and has to be opened again.
- The context keys `formward.token_name` and `formward.token_forms` (`internal/mcpserver/mcpserver.go`) live only inside a request.
- The temporary file behind the page's download is `formward-backup-*.db`.

## Left

- `docs/screenshots/*.png` still show the old name; they are retaken with the new look.
- For `docs/upgrading.md`, which T12 writes: the new subjects of both emails, a new message (D7) and the daily summary (`Formward: 1 submission held for review`), for people who filter on the old ones; and a backup downloaded from the page is now `formward-backup-<day>.db`, while the command's keeps its old start (D13).
- CHANGELOG.md is left to the release.
