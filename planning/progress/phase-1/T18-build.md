# T18 · build

In `internal/screen/internal/score`: `gibberish.go`, `triples.go`, `triples.bin`, `triples.txt` (sources, licences),
`maketable/`; one line of `tooling=`.

## What the check does
- A byte for every triple of letters (18,954 bytes), learned from 49 languages written in Latin letters. A word is
  random when its sum, less 0.2 a letter and 1 a capital after the first, falls under -3.4.
- A letter or pair three times or more in a row is read as twice, and the 6-letter minimum counts what is read.
- Signs nobody sees are passed over. Parts under 6 letters are also read together (8 letters or more, limit 4 lower);
  parts of capitals only or with two digits or more are left out of that.
- Not judged: a part of 0-9 and a-f only, and a part under 8 letters with two digits or more to a letter.

## Numbers
- Open half 17 of 1,066; unseen within every limit. Lowest of the random kinds 91.95%.
- 64 KB, old (1.3.0's check) and new, busy machine, medians: alternating capitals 1.2 / 2.0 ms, one word 0.9 / 2.6,
  a sign every 4 letters 0.9 / 1.7 (measured before the last change, which adds one scan of each part).
- `go generate ./internal/screen/internal/score` gives the same bytes each time.

## The sources
- Pinned: common-voice/common-voice 2dc538396eb26b6d36160e7db1f09ce0c77332b7 (44 `sentence-collector.txt`) and
  unicode-org/udhr e6a1b6f8cb048fba115d6b81bab47875a4eca0d8 (49 Declarations), each file with its SHA-256.
- They stay reachable as long as GitHub serves those commits of those two repositories; nobody promises how long.
- No build and no test downloads anything: the table is committed, `maketable`'s tests use texts and a server of
  their own. Only `go generate` downloads. With the sources gone, the committed table still works.

## Decided
- Limit -3.4, not -3.3: -3.3 needs two Common Voice files that are not `sentence-collector.txt`.
- Accepted: random letters in short parts of capitals only, and half of them swapped for Cyrillic look-alikes.
- "Llanfairpwllgwyngyll…" counts as random letters.
- `maketable` writes to standard output (`own_file_test.go` lets no new function open a file) and stands under
  `score/`, to share how a letter is read.
- README and docs say "synthetic tokens", still true: unchanged.
