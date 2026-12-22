# T18 · build

Commits 8bf1508 and the one after 88c1ac7: `score/gibberish.go`, `triples.go`, `triples.bin` (9,477 bytes),
`triples.txt` (sources, licences), `maketable/`, one line of `tooling=`.

## Numbers
- Open half 3 of 360, unseen 7 of 360 (at most 7, no margin); no message held.
- 24 kinds of random strings: lowest 91.85%; with one letter stretched, at least 9 of 10.
- 64 KB of text, old and new side by side, busy machine: old 0.4 to 2.3 ms, new 1.5 to 7.0 (medians 0.5 to 1.6 and
  1.6 to 4.1).
- `go generate ./internal/screen/internal/score` gives the same bytes each time.

## The sources
- Pinned: common-voice/common-voice 2dc538396eb26b6d36160e7db1f09ce0c77332b7 and unicode-org/udhr
  e6a1b6f8cb048fba115d6b81bab47875a4eca0d8 on GitHub, each file with its SHA-256.
- They stay reachable as long as GitHub serves those commits of those two repositories; nobody promises how long.
- No build and no test downloads anything: the table is committed, `maketable`'s tests use texts and a server of
  their own. Only `go generate` downloads. With the sources gone, the committed table still works.

## Decided
- `gibberishLimit` -4.2, not the rough build's -4, which counted "McKinsey" with the table from the clean texts.
- A letter or pair three times or more in a row is read as twice, and the 6-letter minimum counts what is read.
  "HaHaHaHa" stays as it falls (its capitals make pieces).
- `maketable` writes to standard output (`own_file_test.go` lets no new function open a file) and stands under
  `score/`, to share how a letter is read.
- "Llanfairpwllgwyngyll…" counts as random letters.
- README and docs say "synthetic tokens", still true: unchanged.
