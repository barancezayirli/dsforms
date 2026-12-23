# fix-shared · build

| Item | Now one |
|---|---|
| P1 | `found` (internal/handler/page.go); the three typed readers each hand it what they read |
| P6 | `slices.Sorted(maps.Keys(m))`, at all seven places |
| P8 | `mistakes.FirstOrNone` |
| P9 | `sendCSV` (csv.go) |
| P10 | `store.FormNames`, a plain function of what `ListForms` gave, so no new query; the tokens page was a third copy |
| P15, S3 | `sender.IsBlank`, `TrimBlank`, `Blank`; `isolate` and `deleteTitle` moved to templatefuncs.go |
| person row | the `person` part with `Row`, on Overview and Search |
| S1, S2 | "All time" under "By form"; "Paste the snippet into your site." |

Left as they were:

- P7: question_test.go reads each posting form in its template, with its action and its button. A part
  would hide both, and a new part name needs look_test.go. The check of what asks first would be weaker.
- P12: the bars have other buttons and stay beside their forms (the same check); the two side cards
  share only the `code` part, which they use already.
- P11, as the lead said.

Seen at 390 and 1280: Overview, Search, an inbox with and without messages. Only S1 and S2 differ.
The red of the second commit ran and failed on its five tests, but tdd.sh did not record it: one package
of the command had no test of those names.
