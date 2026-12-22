# T7 · build

Overview, the forms list, new form and settings are built from templates/parts.html.

- Parts gained options, not siblings: page-head `Accent`/`Tag`, field `Placeholder`/select, number `Delta`/`Accent`, code `ID`.
- app.css: 499 lines before, 548 after. `--a-500/700/800`, `.kpi*`, `.spark`, `.codecard*` are gone.
- One measure of a period: `firstDay`. A number that can't be read is a dash.
- `webhook.Sender.Send` words its own reasons, so no caller can repeat the address. Only 307 and 308 are followed.
- The snippet stays in form_edit.html (templates_test.go reads it there), so `code-block` is written by hand.
- Differs from the pictures: today's words are kept where they differ (AC26); settings has two columns, not section tabs.
- Green: `go test ./...`, `make e2e` (265), gates 1-4.
- Gate 5 fails on test time alone, at load 150-175 on 16 cores. No assertion fails. Three of the slow tests are T7's
  (never-a-wrong-number for Overview and forms, many forms): 0.2-0.5 s each alone. `TestSlow_` is the test author's to give.
- At 90 days the chart's columns ran together (older than this task): `barWidthFor`, chart_width_test.go (new).
- Screenshots: planning/qa/phase-1/T7/, 256 colours, cut at 2600 px high.
