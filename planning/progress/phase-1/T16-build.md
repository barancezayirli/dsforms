# T16 · build stage

Built all six items of the brief. Pictures: planning/qa/phase-1/T16/after/ (same names as before/).

| Item | Change |
|---|---|
| 1 | `--field` light #7f949f -> #798e99 (3 to 1 on the page); `.search` edge uses `--field`. Dark needed no new value. |
| 2 | One rule in parts.css for the names of the inbox and of the quarantine on a phone: room for a finger, ring drawn inside it. |
| 3 | Header: sticky and one row only where `.main` is 700 px or more (container query), else it scrolls with the page. The title is cut; actions wrap when not sticky. |
| 4 | The narrow-laptop menu variables are set on `.app`, so pages without a menu keep their word. |
| 5 | Copy buttons carry `data-js hidden`. |
| 6 | `POST /admin/submissions/{id}/read` and `AdminHandler.MarkRead` removed; `Store.MarkRead` stays. testdata/upgrade/make.go still posts to it: it talks to the old release. |

Decisions
- Between 641 px and about 770 px (about 940 with the wide menu) the header is now not sticky. It was two rows there, higher than the 82 px the page allows for.
- The design's formward.css keeps the old `--field`; app.css is darker on purpose (AC33).
- Also fixed on the way: with the wide menu chosen, 641 to 700 px scrolled sideways on inbox and waitlist.

Left
- Quarantine at 390: beside a very long form name, "just now" breaks into one letter a line (`.list-held .cell-form`, static/held.css). Seen before this change's scope; not in the brief.
- Gate: stops at step 1 on the six `Test change:` files of item 6; the other steps were run by hand and pass.
- look.spec.ts "an app in use › form" failed once: it wants "new", which is gone when another test of the same worker opened that message first. Passed alone and on the next full run (661 passed).

## Fix round (W1 to W8)
- W1, W2: one rule in parts.css for a link of one line in a row (names, "review them"; pages.css has the same for a first step): room of 12px over its neighbours, ring inside it, the tick box above it.
- A long name in the inbox on a phone now wraps, as in the quarantine: a cut name has its ring through the cut words. The name is already shortened by the server.
- W3: scroll-padding 88px, and 80px under the bar of a panel. W4: the age does not shrink. W5: `.field-grid` wraps on a phone. W6: the head's buttons are one group. W7: hint and sentence are `data-js`.
- Signups: a date may take two lines in a narrow column, so that it does not stand over "Remove".

## W10
- The inbox and the quarantine are stacked by `@container main (width < 640px)`; `.main` is named, since `.card-list` is a container too. Other lists keep the window's rules (`.list:not(.list-rows)`).
- A window of 640 has a main column of exactly 640: it gets .02px of padding, so that one query covers it.
- Beside a narrow column a stacked inbox row keeps its bin (messages.spec asks for it); a phone has none.
- Quarantine's name column 34%. A tinted stacked row keeps its content 8px off its edges.
