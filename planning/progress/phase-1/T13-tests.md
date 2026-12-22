# T13 · tests stage

Commits: those with `Tests: T13`. No stubs. Each test that is green today went red on a broken line in a throwaway copy. Only the sent page had a rough build, so a test that can't be met is a mistake of mine: say so, don't bend it.

| Item | Test | Now |
|---|---|---|
| AC27 | waitlist_pages_test.go: list, new, settings, "Saved." once, question, pages, none, removed, gone | red; made with a name alone: green |
| AC27, D22 | waitlist_write_test.go: write, mistakes, how it went, who it did not reach (first 100, then "and N more"), the tries, each query refused, the real worker | red |
| AC28, D21 | users_page_test.go: own row, removed, all mistakes, a name taken meanwhile, a new password | red |
| AC28, D21 | tokens_page_test.go: made once, the list, agents off, mistakes, list unreadable, approve, not trusted | red; how long it lasts: green |
| AC28, R13 | backups_page_test.go: what is in it, without a script, the question, a picture, each query refused | red; said after signing in: green |
| all, D22 | settings_failure_test.go: one h1, columns named, each query and each save refused in turn | red |
| lead 1 | typed_direction_test.go: every page that shows typed text, by crawling | red; its reader: green |
| lead 5 | internal/store/same_second_test.go | users red; the rest green, by chance of GROUP BY for waitlists and emails: add the id |
| lead 6 | static_files_test.go: every page loads every file, in one order and version | green |
| shared parts | look_test.go: the list of pages not yet moved is empty | red |
| browser | e2e/settings.spec.ts (44 px and themes green, the rest red), question, lists, look, support/today.ts | red |

## For the builder

- Words are the pictures' (D21; b4.py, b5.py), today's where there is no picture. New: "Type a user name.", "Type a text.", the sentence on Account ("A new password signs you out on every other device. This one stays signed in."), "Messages that came in before the restore began are replaced too.".
- Mistakes go through `mistakes` and the part `field`; the first has `autofocus`, also a textarea. No page has a password in it.
- The sent page: the first 100 in a whole order (a time alone is not one), a reason cut by letters and not bytes (a mail server's may be a megabyte), the page under 1 MB. The tries are `BROADCAST_MAX_ATTEMPTS`; 0 is 3, as in the worker. A rough sent page passed all its tests together.
- Without a mail server the page to write says so before sending: "Email is not set up on this server, … `SMTP_HOST` …", also after a mistake and with nobody on the list. The button stays.
- In the browser tests the shared app has a mail server that never answers (e2e/support/mailserver.ts), so the seeded email is always on its way.
- An unreadable number is "—" or "unknown"; the write page then has "Send to everyone". A save that fails is 500 with what was typed, or a page with an error notice.
- Removing a person keeps the page (`?page=`). Buttons in rows name whom: "Remove omar", "Revoke Script".
- Direction: the nearest element with a `dir` is `auto` (or a `<bdi>`) and its first letter is the typed text's; fields too.
- The file field and "Restore" work as the server sends them; a script may shut the button.
- Static files: base.html is where their order is written; `bare-start` and any page with its own head load all of them.
- internal/handler/templates_test.go: the fixtures use your structs, so they change with them; its words are the new ones.
- F3 changes backup.go: the sentences after a restore are only matched loosely here.

## For the ui-checker (light and dark; 1280, 768, 390)

- waitlist.*: `POST /w/<id>` for people; 54 for the numbers; `UPDATE deliveries SET status='failed', error='550 no such mailbox', attempts=3` for some; no mail server set keeps an email "sending".
- Not drawn: Unsubscribed, This week, roles, the choice "Until", plans.
- settings.tokens.off: start again on the same folder without MCP_ENABLED. Expired: `UPDATE api_tokens SET expires_at='2020-01-01 00:00:00'`. settings.approve: MCP_ENABLED and MCP_OAUTH, then register an app as e2e/support/seed.ts does; not trusted: `/oauth/authorize?client_id=nobody`.
- Look at: a name of 60 letters, the strength bar beside the ring, a Hebrew name in a list, the drop zone by keyboard.
