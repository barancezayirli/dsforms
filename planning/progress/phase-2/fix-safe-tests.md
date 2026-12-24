# Phase 2, the last fixes, first half: the tests

One organization's habits cost no other anything. No stubs: every test calls what is there.

## What is held, and where
- Large exports, `internal/handler/large_export_test.go`, messages and sign-ups alike: up to 200 fields the
  file is as before, to the byte. Beyond, the 200 names that most have keep a column, in the order of the
  alphabet, and "Other fields" is the last one: "name: value" lines in the order of the names. Twice as many
  rows with names of their own take about twice as much, in the file and in memory.
- The turn at the main database, `hosted_held_up_test.go`: each time anything waits for a connection to Acme's
  database, Ben of Boxworks signs in, which is a write to the main one. Every route that changes something
  is asked so, and what the service does by itself. Beside it: a restore that puts a form back between any
  two questions of its deletion keeps the form's address.
- Slow bodies, `hosted_unfinished_test.go`: with room for one organization, a half sent post, a member's
  form or an agent's question to Acme leaves Boxworks answering. One place (`handler.CountedAs`) has 20
  unfinished posts to `/f/` and `/w/` over the service, and the next is told "Too many tries". A file in
  one is neither in memory nor on the disk, which is so today and has to stay.
- One release, `internal/hosted/letting_in_test.go`: `TestWhatIsLetInAtOnceIsOneRelease`.
- `hosted_tests_sent_test.go`: ten test messages in a minute for an organization, also when its database was
  closed meanwhile, and ten confirmations a day to one address over all, also of those who are let in. What
  is beyond is not owed: no round sends it later. An install has neither limit.

## For the builder
- Three places keep the turn while they wait for an organization's database, all through
  `service.Main.AddressLost`: a deletion, a form that could not be made (`Limits.Make`), and the round
  (`takeBack`). Whatever replaces the look inside the turn has to pass the restore test above.
- `TestEveryExportGoesThroughWriteCSV` still wants every file written by `writeCSV`. The tests call it through
  `writes` in `waitlist_export_test.go`, the one line to change if it takes its rows otherwise. Its errors
  say "of 4000", so it still has to know how many there are.
- The counts go by the service's clock (`hostedDeps.now`), which the tests move.
- A deleted form is still answered as gone when its post can't be read (`TestAVisitorIsAnsweredAsOnAnInstall`).
- While red, the tests of the turn take one to two minutes: each write waits its 30 s. Green they take 1 to 5 s.
