# T18 · tests: ordinary names are no random letters
Commit: the one with `Tests: T18`. No stubs: everything goes through `Detail`, `IsSpam` and the real page.
**Builder: don't open `internal/screen/internal/score/testdata/names_unseen.txt`.** The test says only how many of it are wrong.

## Tests (internal/screen/internal/score/gibberish_names_test.go unless named)
- GRD-AC52: the list, 720 words of 22 languages and of products, in two halves of 360 → at most 7 of each count as random letters. The open half is named in the output, the unseen one counted.
- GRD-AC52: every surname × company × place of a language, 1,419 messages a half → none held. Five messages written by hand → none held.
- GRD-AC52: 24 kinds of random strings (8, 12, 20 letters; small, first capital, capitals, mixed; with and without digits), 2,000 each, fixed seed → at least 9 of 10 found.
- GRD-AC52: the real spam in spam_test.go → held, at least the points of before, the other checks' points exact.
- GRD-R23: 13 names with capitals inside, 6 names with loose accents → none counts.
- GRD-R23, added after the build: stretched words, and runs of 200 letters of every letter and pair → none counts; random strings with one letter stretched → still 9 of 10.
- GRD-R23: a random string in a sentence → that string is found (here), and the page shows it (internal/handler/quarantine_submit_test.go).
- GRD-R23: a message held before for "Schmidt" and "Schwarz" → the page shows the same reasons and score (same file).

## Old answers changed
- gibberish_test.go, spam_test.go: Sobczyk and Szczęsny are names now. "Ecthogb" may count: it is from a real spam message.
- boundary_test.go: the skip for "the check no longer flags Sobczyk" is gone; a random name takes its place.
- verdicts.golden, by hand: "crypto" gives no 3 points any more, 14 cases, every hold and accept as before.
- upgrade_use_test.go: 1.1.0 gave "script" 3 points.

## The languages and the review (T18-languages, N1 to N8), added at 9de02ad
- Names: 32 more languages, 20 or more in each half (1,066 and 1,078 names now). At most 1 in 10 of a language, none of its surname × company × place held, the average as before. The unseen half says a language and a number, and nothing when green.
- gibberish_letters_test.go: unseen signs (N1a), short parts (N1b), letters that count (N2), marked and fullwidth letters (N3), numbers (N5), æ œ þ ß (N6).
- 9de02ad: Igbo 8 and 4 of 24, Zulu 5 and 6 of 24, Xhosa 5 and 2 of 22, Azerbaijani 1 and 8 of 22, Greenlandic 3 and 3 of 23, Korean 1 and 3; 45 and 49 names in all.
- The try passes every test: 14 and 12 names, no language over 1 in 10, no message held, the lowest of the random kinds 92.4%.
  - One byte an entry, from -7 in steps of 0.04 (18,954 bytes). With 4 bits no setting holds everything: "McKinsey" and nine in ten exclude each other.
  - Limit -3.3, 0.2 a letter, 2 a capital. Texts: the 29, the 18 of T18-languages without Malay, Azerbaijani, Greenlandic, Maltese; `trust` unchanged.
  - Point 2 (other scripts): their texts in Latin letters made English and Nahuatl worse and none better. Left out; their names pass.
  - N1b: the readings of the short parts added up, limit 4 lower: 66, 87 and 98% found at 8, 12 and 20 letters, no ordinary word hit. At the common limit 86, 96 and 99%, and "node.js/npm" and "dd/mm/yyyy" are hit. Read as one word, 42 of 4,530 pairs of ordinary short words are hit too.
  - `pieces` can go: 16 settings pass without it (limit -3.3, 0.2 a letter, 1 to 1.25 a capital).
- Added at 20b812f, O1 to O4: digits around or in random letters change no answer, small capitals are read as plain letters, no number in base 16 counts. Short parts found, over 60,000 strings each: 85.1 and 97.3% at 12 and 20 letters, just over the 85 and 97 asked.

## Proof
- Red: `go test ./internal/screen/internal/score`, `go test ./internal/handler -run 'TestDecideGolden$'`, `go test . -run 'TestVisitorsAreAnsweredAsBefore$'` for the old answers they hold.
- Green on the try: all packages, but `internal/oldname` and one root test that the try itself breaks (no git checkout, a table read from a file).
- Pass today, seen red on a broken rough build: loose accents, both page tests, TestGibberishAloneNeverHolds, the real spam.
- For the builder: `latinVowels` and the comments in gibberish.go and spam.go (`gibberishWeight` names Sobczyk) describe the old rule.
