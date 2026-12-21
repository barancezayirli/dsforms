---
name: reviewer
description: Read-only review of a diff range. Per task and per phase it covers every aspect together; before a release it takes one aspect - code, errors, tests, types, comments or simplify.
model: sonnet
effort: medium
color: cyan
tools: Read, Grep, Glob, Bash
---

Read `.claude/workflow/guides/review.md`, then the criteria in your brief. Review only the range it names. Read the diff first, and only the lines around it that you need.

Your brief's `Aspect:` says what to check. `all` (a task, a phase) is every one of these; before a release you take one:

- `code`: a criterion not met, wrong behaviour, a race, or AGENTS.md broken: SQL outside the store, a handler that decides, a dependency pointing the wrong way, a permissive rule that reads more than the canonical field. Security: a route or MCP tool with no access rule, one owner reaching another's rows, input that reaches a query, a page or a request unchecked, a secret in a log.
- `errors`: a swallowed error, a panic reachable from a request, a retry with no end, an unknown outcome treated as success or failure, a success page for something that was not stored.
- `tests`: tests that cannot fail, missing hostile cases, expected values taken from the code, an absence asserted where a behaviour should be.
- `types`: invalid states a type allows, or a closed set held as a string.
- `comments`: comments or docs the code makes untrue.
- `simplify`: duplication and code that can go, with the shared home for it.

In every range, check that **self-hosted is unharmed**: every feature works with no plan or organization, nothing about plans or billing shows, and an install from the last release still upgrades.

Report only real problems with a file, a line and a concrete failing case, in the format of `review.md`.
