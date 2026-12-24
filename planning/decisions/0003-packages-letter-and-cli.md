# 3. Two new packages: `internal/letter` and `internal/cli`

Status: Accepted (owner, 2026-12-21, with the plan of phase 1)
The owner's words: "modularity also must".

## Why
Each email is put together where it is sent, so four places would each need the new look. The commands live in `main.go`, where no test reaches them, and they hold three of the four copies of the default data path.

## Decision
- `internal/letter` turns the parts of an email into its HTML and its plain text. It is a leaf: it imports nothing from `internal/`.
- `internal/cli` holds the commands. It imports `config`, `store`, `backup` and `mcpserver`; only `main.go` imports it.
- Large files are cut by subject within their package: `store.go` and `handler/admin.go`.

## What follows
- `AGENTS.md` §3 names both packages, in the task that makes them.
- Later phases add a subject as its own file or package, not inside a large one.

## Since then

- 2026-12-24, phase 2: `letter` imports `sender`, itself a leaf, for the rules about names and addresses; `cli` imports more than the four above, since it runs the commands of the hosted service too. `AGENTS.md` §3 has the list as it is.
