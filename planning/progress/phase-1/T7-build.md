# T7 · build

Overview, the forms list, new form and settings are built from templates/parts.html.

- Parts gained options, not siblings: page-head `Accent`/`Tag`, field `Placeholder`/select, number `Delta`/`Accent`, code `ID`.
- app.css: 499 lines before, 548 after. `--a-500/700/800`, `.kpi*`, `.spark`, `.codecard*` are gone.
- A refused or failed save of form or waitlist settings goes through `refused` (handler/page.go); the code to paste is
  the part `code` (`inPasted` escapes the landing page for the pasted HTML).
- One measure of a period: `firstDay`. A number that can't be read is a dash.
- `webhook.Sender.Send` words its own reasons, so no caller can repeat the address. Only 307 and 308 are followed.
- The snippet stays in form_edit.html (templates_test.go reads it there), so `code-block` is written by hand.
- Differs from the pictures: today's words are kept where they differ (AC26); settings has two columns, not section tabs.
- Green: `go test ./...`, `make e2e` (265), `run-gates.sh --wait` (all 6).
- Two earlier gate runs, at load 150-175 on 16 cores, failed step 5 on test time alone. T7's three never-a-wrong-number
  and many-forms tests take 0.2-2 s alone; `TestSlow_` is the test author's to give if it happens again.
- At 90 days the chart's columns ran together (older than this task): `barWidthFor`, chart_width_test.go (new).
- Screenshots: planning/qa/phase-1/T7/, 256 colours, cut at 2600 px high.
