# T18 · build: stopped on one open choice, not pushed

Commit 8bf1508 (on the merge 6deb88d): `score/gibberish.go`, `triples.go`, `triples.bin` (9,477 bytes), `triples.txt`
(sources, licences), `maketable/`, one line of `tooling=`.

## Passes
- `go test ./...` (before the last edit of `maketable`; `go test .` and `score/...` after it). `make fmt-check lint`.
- Open half 3 of 360, unseen 7 of 360 (at most 7); no message held; lowest of 24 random kinds 91.85%.
- `go generate ./internal/screen/internal/score` gives the same bytes (sha1 121ce5b1).
- 64 KB text: 1.2 to 3.3 ms, before 0.4 to 1.6 (busy machine, 50 runs, 3 times).

## Fails
`make e2e`: 493 passed, 12 failed, all `e2e/names.spec.ts` "200 letters without a blank". It pads names with `OW…`
to stay unheld (line 20); the check now counts that as random letters. The gate was not run.

## The open choice
Stretched and repeated letters ("Nooooooooo", "Soooooooo", "hahahahahaha", "aaaaaaaa") count too; before they didn't.
- Pick: read a letter or pair standing 3 or more times in a row as 2 (`isRandomLetters`). Tried: `go test ./...`
  and `names.spec.ts` (24) pass, both halves 3 and 7, lowest random 91.85%. Needs a test and a line in the spec.
- Or keep the rule and change the padding in `names.spec.ts` (the test writer's).

## Decided
- `gibberishLimit` -4.2, not the rough build's -4: the table from the clean texts (no file headers) counted
  "McKinsey" at -4. -4.05 to -4.4 pass every test.
- `maketable` writes to standard output: `own_file_test.go` lets no new function open a file.
- It stands under `score/`, not `scripts/`, to share how a letter is read.
- "Llanfairpwllgwyngyll…" (58 letters) counts as random letters.
- README and docs say "synthetic tokens", still true: unchanged.
