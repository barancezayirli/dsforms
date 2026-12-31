# T71: an install of 1.3.0 is updated (LCH-AC15)

**Result: right.** Run on 2026-12-30: 1.3.0 built from its tag, filled as its owner would (5 forms, 43 messages, rules,
waitlists, users, tokens, a connected agent, webhooks, both kinds of backup), then updated to `edeea592` word for word as
`docs/upgrading.md` says.

| What | Seen |
|---|---|
| Data | every row of every table as before; tokens, agent, webhooks and settings work; everybody signs in once more |
| Posts | plain, JSON, `_redirect`, a file, ticked boxes, waitlists: all taken |
| Pages | every page answers, no error in the console, requests to its own address alone, one cookie |
| The hosted service | each of its addresses answers "not found" |
| To the outside | nothing left the container in its first four minutes; a post made on purpose was seen |
| New to be seen | two settings: usage data, which is off, and a postal address for emails to a waitlist, which may stay empty |
| Backups | those of 1.3.0 and of today go back in; usage data is off after each |
| Back to 1.3.0 | opens the data with the newer messages, and forward again works |
| Image | starts on the old settings, stops in under a second |

What the guide lacked is in it now: an edited `docker-compose.yml`, people who left a waitlist and an older version,
and three changes that it didn't name.

Not run: the "one container" way with a released image of 1.3.0, a browser other than Chromium.
