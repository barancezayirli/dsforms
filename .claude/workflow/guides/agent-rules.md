# Rules every editing agent follows

Read this, then only what your brief names. `AGENTS.md` is the project's contract; your brief quotes the parts you need.

## Context is the cost

Every line you read or print is paid for again on each later turn.

- Read by range. Search for the symbol first. Never read a whole file over about 20K characters, a whole epic or a whole spec. Don't read a file twice unless it changed.
- Run the narrowest test (`go test ./internal/store -run 'TestPurge$'`), with its output to a file and only the failures read.
- Run only the tests of what you changed: vet, `make fmt-check`, the changed packages, and the task's tests in the root package and `internal/hosted` by `-run`; a changed page's browser specs. Never the whole of the root package or `internal/hosted`, and no whole `-race` run: the full suite runs at the merge, on GitHub, and the long tests at the end of the phase (owner, 2026-12-28). Say in your report what you did not run.
- Do one stage and stop. At about 100 turns with work left: commit, write the hand-off note, and report, without running the gate.

## Hand-off note

End every stage by writing the note your brief names (`planning/progress/phase-N/T<n>-<stage>.md`, committed on your branch), at most 40 lines: commits, what passes, what is left, each decision you made, and the exact file:line of anything the next agent needs. The next agent starts from this note.

## Git

- Commit with explicit paths: `git commit -m "…" -- <paths>`. Never `git add -A`, `git stash`, `git checkout`, `git reset`, or a new or switched branch. Stay in the worktree your brief names.
- Push your branch after every commit when your brief says pushing is allowed. Never force a push, never push `main` or a tag.
- End commit messages with the attribution line your brief gives.

## Tests come first

- A separate agent writes the tests. They decide when the work is done.
- Before your first change run them at the `Tests:` commit with `.claude/workflow/scripts/tdd.sh red -- <narrow command>`; after it, `tdd.sh green -- <the same command>`. A hook refuses a source commit with no red and green since the last commit. A change with no new behaviour says why: `No-red: <reason>`.
- Change a test only when you must, with one line per file in the commit message: `Test change: <path>: <why>`. Leave no stub or skip. The line `Tests: <task>` is the test author's alone: a build's commit never carries it, and `wf test-check` does not count it there. When you changed one, the test check stays red until the test author has judged it: run the gates with `--every`, which goes on past it and reports each other failure and each slow test. Never run the other gates by hand instead: that measures no test's time.
- Never add a sleep, raise a timeout, or weaken an assertion. After three explained failed fixes, stop and report.

## This project's rules

The full text is `AGENTS.md` §3–§7. The ones broken most:

- **Self-hosted gets every feature, with no limits.** Organizations, sign-up, plans and billing exist only in the hosted version. A feature never needs one of them to work, and a self-hoster never sees them.
- **An existing install keeps working.** It upgrades in place, with its data, its form addresses and its settings.
- **No AI in the app.** AI features are MCP tools and skills; the customer's own agent does the thinking.
- **SQL stands only in the packages AGENTS.md §5 names.** Handlers decide nothing about the product.
- **Never write what exists.** Before any helper, query, template part or fixture, search for its shape (what it does, not its name). If it exists, use it. If it exists twice, put it in one shared place first.
- **If you cannot store it, do not report success.** No error is swallowed: returned or shown with its reason, never logged and dropped; no retry without an end.
- **Everything a stranger submits is hostile**, field names included.
- **This repository is public.** No secret, price, customer, or unfixed weakness in code, tests, notes or commit messages.
- An open design decision stops you: report it with the options and your pick.

## This computer is never quiet

- Never wait for a stream, a log or the machine to go quiet or idle. Wait on a named condition with a deadline that says what it waited for and the last value it saw.
- To see only your own messages, fence by a position taken before the action, or filter by an id you created.
- Stop a process by its pid or port (`lsof -tiTCP:<port> -sTCP:LISTEN | xargs kill`), never by a name pattern: a pattern also kills what other sessions started.

## Report

What you ran with its result, what you did not run, each criterion with its test and the sha it passed on, and anything you stopped on. Keep it under 40 lines; details go in the hand-off note.
