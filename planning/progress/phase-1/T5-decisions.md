# T5 · decisions

Lead, 2026-12-21, on the test author's questions (all as the author proposed):
- A part's class is the part's name; its values are Title, Text, Kind, Label and so on (the list is in `T5-tests.md`).
- `app.css` has four named sections: Tokens, Layout, Parts, Pages. A rule under Parts starts with the class of a part of §3a, so the parts stay few.
- The error pages say "Page not found" and "Something went wrong".
- "Close reader" on the message page stays visible until T9 restyles that page.
- T5 gives `Render`, signing in and `NotFound` a page in the look for what goes wrong; T7, T9, T11 and T13 use it for a missing form, message, waitlist or a database error on their own pages. Each got a case for it.
- On a phone a table is a list, so its column headings may go.
- `tokens.html` names a colour no stylesheet defines (a bug of today): corrected here.
- `internal/handler/pages.go` is a list of names: normal review.
