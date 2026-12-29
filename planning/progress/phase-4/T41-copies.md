# T41 · Copies of an install with many freebies

The measurement that design §2 and §5 of phase 4 promised. Program built from 7f7522f8 (go1.25.14), an install,
macOS 27, APFS disk images, so that the disk use counted is the program's alone (deleted temporary files included).
The computer was busy (other builds and tests, indexing; load 5 to 19 on 16 cores): compare with the run without
files, not with anything absolute. Sizes are MiB.

**Data.** 20 forms and 2,000 messages, made through the app. With files: a 10 MB file that does not compress for each
form, by the app's own upload. Data file 2.2 MiB without, 202.7 MiB with (most messages were held as spam, which does
not change the size).

## Three runs each

Visitor: one post a second; the last column is the longest wait. A second round with a post every 50 ms is in brackets,
because a copy takes under two seconds and one a second meets it once or twice.

| | time, s | server RSS at most | disk at most, beside the data | size of the copy | longest post, s |
|---|---|---|---|---|---|
| without: copy by the page | 0.04 to 0.05 | 68 | 3 to 5 | 2.2 | 0.002 |
| without: copy by the command | 0.07 to 0.09 | 62 (command 42) | 2 to 5 | 2.2 | 0.01 |
| without: restore by the page | 0.08 to 0.10 | 70 | 2 to 5 | | 0.005 |
| with: copy by the page | 1.31 to 1.61 | 73 (84) | 607 | 202.6 | 0.017 (0.028) |
| with: copy by the command | 1.36 to 1.74 | 63 (command 43) | 607 | 202.6 | 0.004 (0.017) |
| with: restore by the page | 1.80 to 2.19 | 73 (81) | 606 | | 0.39 (0.61) |

The server at rest has about 61. Every post was answered as a success. Of a restore, posts accepted before the data is
replaced are replaced with it (26 to 28 of 38 or 39 at one every 50 ms), and none after the answer was lost: as
`docs/operations.md` says.

**Answer to "is that fine for copies":** yes for time and memory. The cost is room: three times the copy, for a
copy by the page, a copy by the command and a restore alike.

## "Three times the copy and 100 MB free"

- A restore on one disk takes 2.99 times the copy at its highest (put aside, cleaned with a rewrite, written into the
  database). With the temporary folder on another disk: 2.1 times beside the data and 1 time there.
- A restore into an empty install (a new server) takes 632 MiB for a copy of 202.7 MiB, 3.1 times: the data file itself
  grows too. Three runs, the same. The 100 MB covers it, with about 75 left.
- So the rule is right: not too much, and the 100 MB is needed, not only spare. With 8 MB more than the rule asks a
  restore went through; with 40 MB less it was refused before anything was read, and nothing changed.
- A temporary folder on a small disk of its own is not asked about. With 100 MB free there the restore stopped with
  "The restore could not be started, and not because of the file you uploaded. Your database is unchanged. …", which
  was true; the log names a full disk.

## What it says with too little room

| | what is seen |
|---|---|
| restore, by a client that reads the answer early (curl) | "There is not enough room on the disk to restore this copy: it takes three times its size, and 100 MB more for the messages that come meanwhile. Free at least 42.5 MB of disk space, then try again. Your database is unchanged." |
| **restore, in Chromium** | **none of that: the browser's own error page, `ERR_CONNECTION_RESET`.** 3 of 3 with the 202 MiB copy, and 3 of 3 with a 2 MiB copy. With enough room, 3 of 3 restore. Nothing changes either way |
| copy by the page, 300 or 500 MiB free | status 500, "Something went wrong. The details are in the server log". The log: `database or disk is full` |
| copy by the command, 300 or 500 MiB free | `Error creating backup: … database or disk is full`, exit 1 |
| copy by the page, 660 MiB free | works |

No temporary file was left after any of these, and the next post was taken.

## Not measured

Firefox and Safari (not installed for the tests), a restore behind a reverse proxy, Linux, the hosted service.

## To decide

1. The refusal of a restore does not reach a browser: the server answers and closes while the file is still being sent.
2. A copy (page or command) needs the same three times in the temporary folder, asks nothing before, and says nothing
   about room on the page. The design speaks of the restore only.
