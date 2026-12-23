# fix-last · tests stage
Commits: those with `Tests: phase-1/fix-last`. L was green on a rough build in a throwaway copy, and its breaks turned it red.

| Item | Test | Now |
|---|---|---|
| L1 | internal/mcpserver/webhook_address_test.go: `list_forms` for every kind of token; every tool, with each query refused, asked wrongly, and the log | red |
| L2 | internal/store/capitals_test.go: who is one person; eight who join at once; a data file of 1.1.0 with both spellings; 100,000 people | red; the 100,000 green, and red without an index |
| L2 | internal/handler/waitlist_submit_test.go: the same answer, no second email | red |
| L3 | internal/webhook/limits_test.go: the two tests of blank values and names, with what `sender.Blank` has more | red |

What the tests hold where the brief left it open:
- L1: `list_forms` has `webhook_set`, always true or false, and `webhook_format` (`slack`, `discord`, `generic`) only with an address. A stored format of "" is `generic`, as it is sent.
- L2: A to Z and a to z are the same letter, in the name and in the domain. Every other letter is itself, in the domain too: Ü and ü are two people, as are ß and ẞ, ı and i, the kelvin sign and k. That is SQLite's NOCASE. `LIKE` is not it: `_` and `%` are letters of an address.
- L2: with both spellings on an old list, each of them is answered with the position of the oldest.
- L3: a field whose value nobody can see is left out. One whose name nobody can see has something to read, so it stays, as "no name".
