# Phase 2, the last fixes, first half: the tests

One organization's habits cost no other anything. One stub: `hostedDeps.beyond`.

## What is held, and where
- Large exports, `internal/handler/large_export_test.go`, messages and sign-ups alike: up to 200 fields the
  file is as before, to the byte. Beyond, the 200 names that most have keep a column, in the order of the
  alphabet, and "Other fields" is the last one: "name: value" lines in the order of the names. Twice as many
  rows with names of their own take about twice as much, in the file and in memory. The names `sender` knows
  have a column however few have them. In the last column each further line of a field, of its name too, is
  set in by four blanks, whatever the line ends with (`aBreak`, after UAX 14). A usual name as it is mostly
  written, in small letters and with nothing between them, comes before its other spellings.
- The turn at the main database, `hosted_held_up_test.go`: each time anything waits for a connection to Acme's
  database, Ben of Boxworks signs in, which is a write to the main one. Every route that changes something
  is asked so, and what the service does by itself. Beside it: a restore that puts a form back between any
  two questions of its deletion keeps the form's address.
- Slow bodies, `hosted_unfinished_test.go`: with room for one organization, a half sent post, a member's
  form or an agent's question to Acme leaves Boxworks answering. One place (`handler.CountedAs`) has 20
  unfinished posts to `/f/` and `/w/` over the service, and the next is told "Too many tries". A file in
  one is neither in memory nor on the disk. An organization has 20 requests of members and agents kept, and
  the service 64 MB of visitors' posts; beyond either the organization is opened, which `h.opens` counts.
- What is sent beyond that, `hosted_unfinished_late_test.go`, over real connections: ten seconds in all, counted
  from when its organization is open, over once the body is read. Every case runs for each bound.
- One release, `internal/hosted/letting_in_test.go`: `TestWhatIsLetInAtOnceIsOneRelease`.
- `hosted_tests_sent_test.go`: ten test messages in a minute for an organization, also when its database was
  closed meanwhile, and ten confirmations a day to one address over all, three of them by one organization,
  also of those who are let in. What is beyond is not owed: no round sends it later. What surely was not
  sent counts for neither, and what one count refuses uses up nothing of the other. An install has no limit.
- The crowd, `hosted_crowds_test.go`: a slow mail server holds as many open as may be, each by its own email.

## For the builder
- `beyond` is the time for a body beyond what is kept, and 0 the usual ten seconds. `hosted_ahead_test.go`
  calls `ahead` as it is now.
- `TestEveryExportGoesThroughWriteCSV` still wants every file written by `writeCSV`. The tests call it through
  `writes` in `waitlist_export_test.go`, the one line to change if it takes its rows otherwise. Its errors
  say "of 4000", so it still has to know how many there are.
- The counts go by the service's clock (`hostedDeps.now`), which the tests move.
- A deleted form is still answered as gone when its post can't be read (`TestAVisitorIsAnsweredAsOnAnInstall`).
