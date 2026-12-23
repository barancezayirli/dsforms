# Phase 1 QA round, part A

Commit `8efc910bbefa7c3d05ecd2f37295a6a05790e81a` (feature/phase-1), built and checked in a worktree of its own.

## How it was started

- Native: `go build` of the commit, and of the tag `v1.3.0`, run on ports 18300 to 18309 with disposable data. The upgrade ran on copies of `testdata/upgrade/v1.3.0.db` with the settings of `v1.3.0.env` (only the listen address, the data path, the backup folder and the mail port changed).
- Docker: an image of the commit, an image of `v1.3.0`, and `ghcr.io/barancezayirli/dsforms:1.1.0`, with containers and volumes named `qa1-...`.
- Mail: Mailpit on ports 18310 and 18311.
- Everything started was stopped and removed afterwards. The computer was busy.

## Result: 24 pass, 2 fail, 0 blocked

| ID | What was done | What was seen | Verdict |
|---|---|---|---|
| AC1 | Searched 54 admin and visitor pages with their headers, the emails and their source, six webhook posts in three formats, command help and errors, the MCP handshake and lists, the consent page, and the guides | The only hits in the running program are the old menu setting's key in the pages' script (on the kept list). Guides keep it only for the service, container, volume, data file and image names | pass |
| AC2 | `initialize` on `/mcp` with a new token | `serverInfo` name `formward`, title `Formward`; instructions say Formward | pass |
| AC3 | Ran 1.3.0 and the new version side by side on two copies; compared counts and rows, 20 MCP answers, 8 settings pages, 8 CSV exports, the list commands | 5 forms, 52 messages, 8 held, 3 waitlists, 8 signups, 4 users, 10 rules in both (both purge the one held 31 days at start). Rows, settings and exports identical. Two searches gave the same messages in another order (newest first) | pass |
| AC4 | Posted from another origin to two form addresses of 1.3.0 | 302 to the form's own target; one row more in each form | pass |
| AC5 | Read messages with four 1.3.0 tokens, then an expired and a revoked one | The four read; expired and revoked get 401 | pass |
| AC6 | Renewed with the refresh tokens of connected 1.3.0 apps | `assistant` (twice) and `helper` renew and can call tools. `idle` and `disconnected` are refused, as 1.3.0 refuses them | pass |
| AC7 | No `DB_PATH`, a volume with `dsforms.db`; also the 1.3.0 Compose install rebuilt | Starts, shows the old forms, no `formward.db` appears | pass |
| AC8 | No `DB_PATH`, empty volume | `/data/formward.db` is made | pass |
| AC9 | No `DB_PATH`, both files | Exit 1: "Found both ... Set DB_PATH to the one to use.", with size and date of each. The commands say the same. With `DB_PATH` set it starts | pass |
| AC10 | Data file renamed to what a restore sets aside; started without and with `DB_PATH` naming it | Both exit 1 and name `dsforms.db.rollback` and its log, and say how to put them back (made by renaming: a restore was not interrupted for real) | pass |
| AC11 | `docker compose exec dsforms ./dsforms backup create` on the upgraded Compose install | "Backup created: /data/backups/dsforms-backup-...db"; the file holds the 3 messages | pass |
| AC12 | No `DB_PATH`: on an empty volume `user add` and `token create` first, then the server; on an old-file volume each command | One data file each time: `formward.db` on the new, `dsforms.db` on the old; the server sees what the commands made | pass |
| AC13 | Read `docker-publish.yml`, `auto-tag.yml` and `Dockerfile`; built the image once | One build step pushes the tags of both image names. Nothing was published | pass |
| AC14 | Downloaded a backup from 1.3.0, restored it on an empty new install through the page and its question | "Everything is back..."; 5 forms, 52 messages, 8 signups, 4 users, 10 rules; messages shown. `A/ac14-restored.webp`, `A/ac14-inbox.webp` | pass |
| AC15 | Running containers of 1.1.0 and of 1.3.0 with forms and messages; followed "One container" line by line. Changed: own container names, a local image in place of the unpublished one, no `docker pull`. 1.3.0 also by "Compose with the source code" (checkout in place of `git pull`) | Every line worked; Formward shows the messages. `A/ac15-from-110.webp`, `A/ac15-from-130.webp` | pass |
| AC36 | Sent each email for real and drew it at 600 and 390, light and dark, beside the pictures | All match but one place: in `message.many` and `message.long` the line "And 3 more fields..." / "The message goes on..." stands above the text or button; the pictures have it under the button. `A/email-*.webp` | **fail** (small) |
| AC37 | Read the text part of each | Same title, fields, text, list, links and footer | pass |
| AC38 | Sent HTML, Markdown, image and link text in name, field name and message | Shown as typed; no picture, bold or link of the visitor's; the only links are the app's own | pass |
| AC39 | Read the menu at 1280 and opened it at 390 | Home, Forms, Waitlists, Quarantine, Filter rules, Users, API tokens, Backups (and the logo and the account at the foot) | pass |
| AC40 | Overview with data | One chart over time (submissions per day); the four numbers have none. `A/ac40-overview.webp` | pass |
| AC41 | Deleted a form in the admin, posted to it from a page on another origin at 390 | 404, "This form is no longer here", "Your message was not sent...", no link. `A/ac41-gone-390.webp` | pass |
| AC42 | Same with `Accept: application/json` | 404, `application/json`, `{"error":"form not found"}` | pass |
| AC50 | 13 posts each to a form and a waitlist, classic and in parts: odd field names, repeats, empty, wrong address, honeypot, spam, random letters, over the limit | All 26 pairs gave the same status, answer, stored data, score and held state; the built-in pages the same for a good and a wrong post | pass |
| AC51 | An 8 MB file in a post slowed to 1.5 MB/s; looked at the server's open files mid-upload and at changed files after | Only the data file and log open; no file holds the file's bytes; stored `"cv":"my cv.pdf (file not kept)"` | pass |
| AC52 | Own list: 381 names, companies and words, 16 language groups, each posted alone, then 293 messages made of them; 8 spam samples of the tests on 1.3.0 and new | 2 of 381 count as random (0.5 in 100): "Llanfairpwllgwyngyll", "Scvrnkls". 3 of 293 messages made of list words only were **held** (score 6): each has one of the two in two fields (company or name, and message). Checked twice. All spam still held, scores equal or higher | **fail** (edge) |
| AC47 | Wrote to 8 people with `{{name}}` in subject and text | Each with a `name` reads their own. Where the name is empty or holds an address it is left out, as the guide says. See finding 1. `A/ac47-sent.webp` | pass |

## Extra findings

1. A sign-up sent with `Name` or `full_name` shows that name on the waitlist's page, but its emails say "Hi,": `{{name}}` takes only the field spelled `name`. The guide doesn't say so.
2. A search by an agent now lists the newest first; 1.3.0 listed by relevance. The upgrade guide doesn't say so.
3. With `DB_PATH` naming a file that isn't there (`/data/formward.db`) beside `dsforms.db.rollback`, the server starts empty without a word. The next start with no path then refuses and names both.
4. WebKit (headless): a post with a 20 MB file shows "That was too long", but the page's loading never finishes (`readyState` stays `loading`). Chromium finishes; the answer to `curl` is complete. Not checked in Safari.
5. The daily quarantine email goes out only 24 hours after a start, so an install restarted more often never gets one (read in the code, not waited for).

## Also checked

- Files from another origin: Chromium and WebKit, 5 MB taken (direct and slowed), 20 MB refused with "That was too long". **Firefox not checked**: the browser installed for e2e does not start here ("Could not find profile folder").
- Self-hosted: 16 admin pages mention no plans, billing or organizations.
- Going back from the new version to the 1.3.0 container, by the guide: works, the messages are there. `A/extra-goback-130.webp`

## How two things were made

- The daily quarantine email was sent with a small added program in a throwaway copy of the source that calls the product's own digest and mailer, instead of waiting 24 hours.
- The data of an interrupted restore (AC10) was made by renaming files in the volume.

## E2E

Run by the lead.
