# T36 build, part 2: the pages

Done: `internal/handler/twenty_page.go`, `twenty_step.go`, `templates/twenty.html`,
`form_step_twenty.html`, the `connection` part. Screens in `planning/qa/phase-4/T36/`
(light 1280, dark 390).

Fixes asked after the first push (tests of phase-4/t36-reds, merged and green):

- A code of Twenty's is in a logged error only where it has the shape of one.
- Connect counts as a test where those are limited. Turns keeps a hash of address and key, and
  drops the lines that nobody is at and that count nothing any more.
- A post with more rows than the page had is refused. A page has 50 rows at most; names from
  messages and Twenty's own fields are offered up to a size, and mapped ones always. The choices
  are still written in each row: a select has its own, without a script.
- A version of any length is told as major.minor.

Not drawn, for the owner to see: all words of Twenty in `form_step_words.go` marked so; the
Disconnect button on the lost page; the card with what was missed; "The key holds until <day>";
the page of a step shows a row for each field of the form; "Choose a field for Name or Email.";
versions older than 1.17 are refused. The hint names "APIs & Webhooks", as the test wants; the
drawing says "APIs and webhooks".
