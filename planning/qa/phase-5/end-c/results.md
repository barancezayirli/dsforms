# Phase 5, QA round, part C: screens (commit ee377bfe)

The built program, Chromium at 1280 and 390, light and dark (320 and 768 for overflow), an install and the hosted
service with made-up data. WebKit: one state of each screen. The states are those of `e2e/support`, each beside its
drawing. The computer was busy.

| Criterion | What was done | What was seen | Result |
|---|---|---|---|
| AC1 | Opened a message with 0, 3 and 10 tags, in the panel and as a page; added and removed by keyboard and without a script; a tag of 40 and 41 letters, Arabic, an emoji, an eleventh tag | As drawn; "by agent" shown; refusals say why; focus stays in the panel. `ac1-*` | PASS |
| AC2 | 91 messages with two tags; filtered; page 2; next three times; Esc; a tag nothing has; 300 tags | Counts, filter and empty state as drawn; page 2 and next stay in the filter. `ac2-*` | PASS |
| AC4 | "Run it for" with a tag, no tag, an emoji, a wrong tag in Twenty | The states with a tag and its error match `form.action.tag`. `ac4-*`. See F1 for "Every message" | PASS |
| AC6 | New token and approval page, with mistakes, two organizations, no agents in the plan; a token with Tag and Set up forms; old tokens in the list | Tag and Set up forms as drawn, unticked; old tokens keep their list. Older texts (Read, Write, Delete, the lines above them) differ from the drawing and are those of the released version. `ac6-*` | PASS |
| AC9 | A step that waits: list, page, turned on, removed (with the question, Esc), changed meanwhile, a member on hosted; without a script | As `batch-9`, with the differences already accepted. `ac9-*` | PASS |
| AC12 | Skills page: on, off, no OAuth, plan without agents, member; copy, download, without a script; tool names in `skills/` against the server | As `settings.skills`; all 13 tool names exist. `ac12-*` | PASS |
| Firefox | Start the browser | It does not start on this computer ("Could not find profile folder") | NOT DONE |

Over all states: no sideways scroll, no cut or overlapping text, no target under 44 px at 390, no axe finding, no
console error or unexpected failed request, nothing moves with reduced motion.

## Findings

- **F1.** The page of an action shows the field "Tag" and "Used on this form" also with "Every message" chosen; the
  drawings (`form.action.*`) show neither then. A tag typed there is dropped without a word: the action is saved for
  every message, and the answer is "Saved." Steps: a form with tagged messages, After a submit, Add an action, webhook,
  type an address and a tag, leave "Every message", Save action. `f1-*`
- **F2.** At 1280 the line of tags over an inbox shows three rows and scrolls inside; nothing shows that there is more,
  and "200 most used" stands at its end, out of sight. At 390 a half chip shows it. (minor)
- **F3.** "Used on this form:" lists up to 200 tags as one text (about a phone screen and a half), and does not say that
  others are left out. `f3-used-tags-hint-390.webp` (minor)
- **F4.** Freebie with a waiting link beside a given one: the card that waits is wider than the two cards under it, so
  their right edges do not line up. `f4-freebie-cards-widths.webp` (minor)
