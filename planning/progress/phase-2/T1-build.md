# T1 · build

Commits: `55d7509` the move; `34b867f` `store.OpenWork`; the next one, two at once; then AGENTS.md §3, §5.

## The proof (gives 0; run from the root)

    go run planning/progress/phase-2/T1-same.go -but Alter -but Create -but ErrNotFound -but FirstAdmin -but In \
      -but InLine -but Migrate -but New -but Store -but conn -but migrate -but prepare -but runAlterMigrations \
      -but peopleSchema -but "package comment // Package access holds who may come in: people and their passwords, sessions, API" \
      -but Close -but DB -but acceptAll -but admin -but inLine -but isBusy -but issue -but mustBeDead -but mustBeLive \
      -but mustNew -but newClient -but newCode -but newUser \
      9082cd6 55d7509 dbconn.Connector=connector dbconn.Guarded=guarded dbconn.OpenFile=openFile \
      dbconn.Timestamp=sqliteTimestamp dbconn.TimeValue=sqliteTimeValue dbconn.RowScanner=rowScanner \
      dbconn.ExecQuerier=execQuerier .CopyOver=copyFrom .Clause=clause access.Accounts=Store

## Why each `-but`

- `Store`: the store embeds `access.Accounts`; `Work` and the two token-use fields went there.
- `New`: its file-making is now `dbconn.Create`. In the tests, a `New` of access's own that opens a file for people.
- `Create`, `InLine`, `In`, `FirstAdmin`, `Migrate`, `Alter`, `conn`, `peopleSchema`, package comment: new, each the
  other half of a cut or the way in to what moved. `Alter` is the old loop, so that the two ALTER passes share it.
- `prepare`, `migrate`, `runAlterMigrations`: cut in two, people's half in access.
- `ErrNotFound`: each of store and access names `sql.ErrNoRows` for its own lookups.
- `inLine`: asks `Connector.InLine` instead of the queue's fields.
- `newUser`, `admin`, `newClient`, `newCode`, `acceptAll`, `issue`, `mustBeLive`, `mustBeDead`: copied to
  `store/people_test.go`, since tests of the store that stayed use them too. `isBusy`, `mustNew`, `Close`, `DB`: the
  same for access's tests, in `access/access_test.go`.

## Decisions

- `FormScope` is in `access`: a token answers with one, and access may not import the store.
- `dbconn` also holds the time layout, `RowScanner`, `ExecQuerier` and `Alter`, which both packages need.
- An organization's `Store` has its `Accounts` too: what is asked of them is "no such table", not a nil pointer.
- Two at once: `dbconn.ping` asks again only on busy, up to `turnWait` (30 s) from the first try. A file that is
  there opens with one ping as before. `turnWait` is now a duration, the same 30 s.
- `handler/oauth_token_test.go` imports access as `accounts`: it has a variable called `access`.
## Fix round

- A1, A4, A5, A6 and `FirstAdmin`'s hidden error are built; `store/kinds.go` tells the two kinds of file apart.
- Added with A4: `Usable` refuses a number, which a restore would copy and the next start refuse.
- Two tests changed by the builder, for the test author: a `users` fixture without `is_default_password`, and one new.
