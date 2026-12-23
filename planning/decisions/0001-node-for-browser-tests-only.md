# 1. Node is a tool for the browser tests, never for the product

Status: Accepted (owner, 2026-12-21, with the plan of phase 1)

## Why
Some faults show only in a browser: a script error, a missing file, a page wider than a phone. The Go tests can't see them.

## Decision
Browser tests use Playwright, in `e2e/`, with its own `package.json` and lock file. The product stays one Go program with its five direct dependencies, and is built without Node.

## What follows
- Building or running Formward never needs Node. Running its browser tests does.
- Nothing in `e2e/` is embedded in the program or copied into the image.
- Rejected: a Go library that drives a browser. It would be a sixth dependency of the module, against `AGENTS.md` §4.
