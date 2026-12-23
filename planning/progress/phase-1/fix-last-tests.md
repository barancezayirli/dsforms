# fix-last · tests stage
Commits: those with `Tests: phase-1/fix-last`. L and M were green on a rough build in a throwaway copy, and its breaks turned them red.

| Item | Test | Now |
|---|---|---|
| L1 | internal/mcpserver/webhook_address_test.go: `list_forms` for every kind of token; every tool, with each query refused, asked wrongly, and the log | red |
| L2 | internal/store/capitals_test.go: who is one person; eight who join at once; a data file of 1.1.0 with both spellings; 100,000 people | red; the 100,000 green, and red without an index |
| L2 | internal/handler/waitlist_submit_test.go: the same answer, no second email | red |
| L3 | internal/webhook/limits_test.go: the two tests of blank values and names, with what `sender.Blank` has more | red |
| L1 | upgrade_test.go: an agent's answers after an upgrade, without the address | red |
| M1 | settings_done_test.go; e2e/support/actions.ts, which runs with a script and without | red; after a send green |
| M2 | waitlist_sent_test.go: the bar in nine states | red |
| M3 | internal/screen/internal/score/gibberish_once_test.go; the golden verdicts and the real spam as they were | red; the robots green |
| M4 | internal/handler/confirmation_test.go, internal/store/recipient_test.go | red |
| M5 | datafile_beside_test.go: the built program and its log | red |
| M6 | internal/handler/digest_test.go: seven runs in five time zones, with a clock of their own (testing/synctest) | red |
| L2, M4, M6 | upgrading_changes_test.go: what the guides say | red until the guides are written |

What the tests hold where the brief left it open:
- L1: `list_forms` has `webhook_set`, always true or false, and `webhook_format` (`slack`, `discord`, `generic`) only with an address. A stored format of "" is `generic`, as it is sent.
- L2: A to Z and a to z are the same letter, in the name and in the domain. Every other letter is itself, in the domain too: Ü and ü are two people, as are ß and ẞ, ı and i, the kelvin sign and k. That is SQLite's NOCASE. `LIKE` is not it: `_` and `%` are letters of an address.
- L2: with both spellings on an old list, each of them is answered with the position of the oldest.
- L3: a field whose value nobody can see is left out. One whose name nobody can see has something to read, so it stays, as "no name".
- M2: with something failed the bar is full once nobody waits. Its label may say how much was sent, never more than that.
- M3: a word is the same in other capitals and with other signs around it. A field that holds it beside a second odd word gives the points for the second. A file's name neither counts nor hides a word (part_names_judged_test.go).
- M3, the numbers, over every message the tests judge: real ones 12 and 11,038, none held before or now; one name in several fields 6,432, 84 held before and none now; real spam 11 and robots 2,000, 11 and 1,999 held before and now; the golden verdicts and the submits 44, 16 held, no score changed. Two different odd words in two fields still hold a message: 3 of 20,811 pairs of words of one language.
- M4: the field that the list takes, and then what an email leaves out of a name.
- M5: files that hold something, by the app's two names, in the folder of the path that was set: formward.db too, and the copies of both. Only while the file is a new one.
- M6: `Digest.Start` takes the time zone; its body is as it was. A program that is off at eight sends nothing that day; the next email lists all that waits.
