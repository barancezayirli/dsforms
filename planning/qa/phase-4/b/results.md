# QA round, part B: what a visitor and the people on a waitlist see and get

Commit 5243ad85, built with go1.25.14. By hand in the built program, driven with a browser and with plain requests.

How it was started:
- An install on empty data (AGENTS.md, "Start the app"), with its own data folder, Mailpit for mail, and a small TLS proxy
  in front, so that BASE_URL is https. The proxy gives each request a made-up visitor address, so that the many test posts
  from one machine are not held as repeats. BROADCAST_THROTTLE_MS was raised to 6000 for AC45.
- A website of another origin (http://localhost, another port) with plain forms and with the line of the ready-made form.
- A second install on empty data (AC39, the restore) and a third on a copy of data made by release 1.3.0 (AC41).
- The hosted service on an empty folder, a made-up plan, sign-up through its own pages (AC39, AC41, AC47).

No criterion of this part needed time to pass, so the clock of the browser tests was not used. All names are made up.

| AC | What I did | What I saw | Verdict |
|---|---|---|---|
| 21 | Added a waitlist step to a form, sent a message through the ready-made form on the other site | Position 1 on the list; the confirmation came, with the name and the position (AC21-*) | PASS |
| 22 | Sent again with the same address in other capitals, and joined again with a plain form. Then left the list and sent the form once more, "Not spam" included | On the list once, one email, the message says "Already on the list". After leaving: still "unsubscribed", no email, "Waitlist step not done, Left the list" (AC22-*) | PASS |
| 24 | Chose four fields, sent posts with more fields under odd names (plain and multipart) | Only the chosen fields are stored and shown (AC24-*) | PASS |
| 25 | Left required fields out, sent blanks, a wrong address and a word as a number: plain page, script, ready-made form. Back afterwards | Refused with 422, each field named with its reason on the page, in the JSON answer and beside the field. Back keeps what was typed (AC25-*) | PASS |
| 26 | Renamed the trap field, copied the code, posted as a bot | The code and the ready-made form carry the new name. The new name is trapped, nothing stored (AC26-*) | PASS |
| 28 | Pasted the copied line into a page of another origin, filled it in | The form shows, the thank-you text shows, the message is in the inbox (AC28-*) | PASS |
| 30 | Made sending fail: no network, 500, 429, 503, 413, and a message that really is too long | Everything typed stayed; a sentence says why, the button reads "Try again"; it then went through (AC30-*) | PASS |
| 31 | Tab, typing and Enter only: empty, wrong address, then right | All reached in order; focus goes to the first wrong field, which is marked invalid and described by its error; focus goes to the thanks. Checked in the browser's accessibility tree; no screen reader was run (AC31-*) | PASS |
| 33 | Plain posts from the other site: a file, a link, no address; an install without mail | The page gives the file (same bytes) or the link; it names the email only where there is an address and mail is set up (AC33-*, AC39-restored.txt) | PASS |
| 35 | Sent a spammy message to a form with a freebie, then "Not spam" | The plain page, no email while held; one email after, its button gives the file (AC35-*) | PASS |
| 36 | Sent the form five times with one address, with capitals and a "+" part | One email (AC36-*) | PASS |
| 37 | Names with web addresses and an email address, in the freebie's email and a waitlist's confirmation | None of them in any email; an ordinary name is (AC37-*) | PASS |
| 39 | "Download a copy", restored into an empty install; on hosted "Export everything" | Both hold the file; a visitor of the restored install got the same bytes (AC39-*) | PASS |
| 41 | Install: never touched, switched on, switched off. A copy of 1.3.0 data. Hosted: as it comes, switched off | Install and updated install show no name anywhere until switched on; switched off it is gone from the pages, the form and the emails; hosted shows it until switched off (AC41-*) | PASS |
| 43 | Opened the link three times, then pressed the button; Back, again, a changed link | Opening changes nothing; the button ends the emails; a wrong link says it does not work (AC43-*) | PASS |
| 44 | Sent the request a mail program's button sends (RFC 8058) to the address in the head of the email, without a cookie, twice | 200, no redirect, no cookie, no question; the person is unsubscribed (AC44-*). No real mail program was used | PASS |
| 45 | Left while a sending was under way, before that person's turn; then sent again | Neither that sending nor the next reached them (AC45-*) | PASS |
| 46 | "Join again" (also from a second tab), and left again and signed up again on the site | Back at the same position both times (AC46-*) | PASS |
| 47 | Hosted: an outside address said yes, got a message, opened the link in it, pressed the button | Opening changes nothing; the button ends the emails; the step's own page says the address said no; the next message's email is not sent and says why (AC47-*) | PASS |
| 51 | Made one form with each choice | One opens on the ready-made form, the other on its address and code (AC51-*) | PASS |
| 52 | Saved each section of one form and read all inputs of all sections before and after | Only the saved section changed; the address in Basics also is the first email action, as the design says (AC52-*) | PASS |

PASS 21, FAIL 0, NOT DONE 0.

The E2E suite was not run in this part.
