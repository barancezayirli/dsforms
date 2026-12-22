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

## Second round: more languages and the review (89d8931); not pushed, one choice open
Passes: `go test ./...`, `make e2e` (505). One byte an entry (18,954 bytes), 49 languages, N1 to N8; `pieces` is gone.
- Both halves: 17 of 1,066 open; unseen within every limit. Random: lowest kind 91.95%; in short parts 64.7, 86,
  98.2% at 8, 12, 20 letters.
- 64 KB, old (1.3.0's check) and new, busy machine, medians: alternating capitals 1.2 / 2.0 ms, one word 0.9 / 2.6,
  a sign every 4 letters 0.9 / 1.7.
- The choice: the try also read two Common Voice files that are not `sentence-collector.txt`
  (`server/data/sw/batch-1-19-11-2021-contributors-set.txt`, `server/data/rw/partner-10.rw.txt`). Built here:
  without them, limit -3.4 (-3.35 to -3.5 pass everything; at -3.3 English has 3 of 26, one over). The other way:
  add the two files and keep -3.3 (lowest random 92.4%, short parts 65.8, 86.5, 98.2%); their CC0 rests on the
  repository's README alone, and `maketable` would need two files for a language.
- `ḿ` (Yoruba's text) is read too. The capital costs 1.
