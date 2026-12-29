# T39 build

## Done
- Store: `forms.ready_*`, `submissions.sent_key`; a second try of one filled-in form is found inside the write that would store it (`internal/store/waiting.go`), among the messages of the last 24 hours, so that it needs no new index.
- Repeat check: a try with the key and words of one before counts once (`SeenTry`).
- The script says by itself only a needed field that is empty and an address that the browser refuses; all else is the server's.
- `.claude/workflow.conf`: `ready` joins the files with a strict review.
- Visitor page `/f/{id}/form`, `/embed.js`, the section Ready-made form, the choice on a new form, a paragraph in `docs/configuration.md`.
- The page carries only the two icons it shows: the whole sprite has names such as slack-logo.

## Fix round (G1 to G3)
- `form.js` reads nothing off the form; what throws is "It was not sent". A needed field that came in is taken from the page as it is now.
- The repeat check drops a try once its message is stored; a later try of it is counted, and taken back when the store had the message (`Settle`). No ten minutes needed. One gap: two equal posts at once can, by timing, count as none.
