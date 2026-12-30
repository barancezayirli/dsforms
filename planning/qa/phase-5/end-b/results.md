# Phase 5 end, QA part B: what comes in

Commit `ee377bfe`. Machine busy with other work.

## How it was started

- Install: `go build` with go1.25.14, run on `localhost:8421` on empty data.
- Hosted service: the same program built for Linux, in a container on `localhost:8422` on an empty folder, with a
  made-up plan, sign-up through its page and Mailpit for mail. The container network uses addresses that count as
  public, so the unchanged program could reach the made-up Twenty over HTTPS with a throwaway certificate.
- Made-up Twenty: `internal/twenty/twentytest` behind a small program of the round (not committed).
- Somebody's website: a page on `127.0.0.1:8423`, another origin, opened in Chromium.
- All addresses are `example.com`. Keys of thank-you pages are blanked in the files.
- Upgrade from the version before: not part of B. E2E suite: not run (the brief rules out a whole suite).

## Criteria, on the install and on the hosted service

| AC | What was done | What was seen | Verdict |
|---|---|---|---|
| AC16 | `fetch` with JSON from the other origin to a form and a waitlist: accepted, refused (nested, list in list, same name twice, not an object, empty, broken, over 64 KB, bad address, missing chosen field, unknown address), held, trapped. One accepted and one held compared by status, all headers and body, each on a fresh start and checked in inbox and quarantine | The page read every answer to JSON. Accepted and held: same status, headers and body on a form without a freebie. With a freebie the held one has no key in `thanks`, as design E2 and E70 say. Cookies, PUT and other addresses stay unreadable | PASS (`ac16-*`) |
| AC17 | Chosen fields with "Work email" of the kind Email and a freebie; sent as a plain post from the other origin and as JSON, also in parts; opened the message | Reply leads to `mailto:` that address; freebie on the thank-you page and by email to it; in Twenty; a waitlist step added it; a block rule on it held the message | PASS (`ac17-*`) |
| AC19 | Three ticked boxes of one name, sent by a real form, in parts with a file, and as JSON | "Design, Hosting, Support" on the message page, in the email (text and HTML), in the CSV export and in the note in Twenty; on hosted also in the organization's file | PASS (`ac19-*`) |

In `ac16-install.json` and `ac16-hosted.json` all requests came from one address within seconds, so several that are
labelled as accepted were held for repeat sending. Their answers were the same. The comparison of accepted against held
is in `ac16-*-held.json`.

## Around the criteria

- Preflight answers alike for a form and a waitlist that exist and that don't; admin addresses answer 405.
- A number is kept as written (`1.50`, a number of 20 digits), true and false as words, null as not sent.
- `text/plain`, `text/json` or no Content-Type with a JSON body: 400 with the visitor's page, readable by the script.
- A JSON body sent as `application/x-www-form-urlencoded` without `Accept`: taken as one odd field name with no value,
  answered with a redirect that the script can't follow.
- A byte order mark before the object: 400 "send one JSON object with simple fields".
