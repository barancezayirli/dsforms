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

## Today and the rough build
| | today | rough build |
|---|---|---|
| open half | 96 of 360 | 1 of 360 |
| unseen half | 90 of 360 | 5 of 360 |
| messages held, of 1,419 each | 310 and 233 | 0 and 0 |
| random, 8 letters: small or capitals / mixed | 53% / 89% | 91% / 93% |
| random, 12 / 20 letters, small | 59% / 44% | 98% / 100% |

The idea: how often three letters follow each other in ordinary text of 29 languages, one table for all of them, start and end of a word included, accents taken off (18,954 entries of 4 bits). A word's values are added up, and under a limit it is random; a word with capitals inside is judged whole and in its pieces, less some points for each capital, and the better one counts. Parts beside `/ - & '` are judged alone, and under 6 letters not at all.

- The margin is narrow at 8 letters: 90.6% with the setting in the table. Limits from -4 to -5 have a passing setting.
- Pairs of letters are not enough: 55 to 84% at 8 letters, by the text they were counted in.
- The text: the `sentence-collector.txt` files of Mozilla's Common Voice (CC0, by its README) and the Declaration of Human Rights. Word lists under a share-alike licence did no better.

## Proof
- Red: `go test ./internal/screen/internal/score`, `go test ./internal/handler -run 'TestDecideGolden$'`, `go test . -run 'TestVisitorsAreAnsweredAsBefore$'` for the old answers they hold.
- Green on the rough build: all packages (`internal/oldname` needs a git checkout and wasn't run there).
- Pass today, seen red on a broken rough build: loose accents, both page tests, TestGibberishAloneNeverHolds, the real spam.
- For the builder: `latinVowels` and the comments in gibberish.go and spam.go (`gibberishWeight` names Sobczyk) describe the old rule.
