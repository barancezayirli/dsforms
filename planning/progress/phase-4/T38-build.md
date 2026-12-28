# T38: the build

Commits: aed72de8 (`internal/fields`), f5f8f677 (store, takeout), eca2db58 (submit), 4b53ccf9 (AGENTS.md §3, §8),
2abaab8e (any field asks nothing more), the merge of `t38-tests-add` 12487dc1, then the pages (the commit with this note).

## Rules and save (for T34 and T39)
- `fields.Rules{Any, List}`, `Field{Name, Kind, Required}`, `Kinds`, `Most`, `Label`, `Rules.Judge`, `.Files`, `.Lacking`.
- `store.FieldRules`, `store.SaveFields(form, rules, trap)`: judges and writes in one; a refusal is `fields.Mistakes`
  (`errors.As`) with `Rows`, `List`, `Trap`. The trap is held against the messages only when its name changes.
- A write for each section (`internal/store/sections.go`); `UpdateForm` is gone (tests use `updateForm`).

## Pages
- `internal/handler/form_sections.go`, `forms_saves.go`, `forms_fields.go`; one template, `form_edit.html`.
- A list in order, for T34: `lines lines-sorted` + `data-sorted-rows`, three buttons written in the page (no part:
  `question_test.go` reads a button only beside its form), `pressSorted` (`forms_sorted.go`), `static/sorted.js`, which
  also asks before typed words are lost (`data-unsaved`; `"changed"` where the page shows what is not saved).
- The E49 warning uses `rules.Lacking` on the last message that the page reads.

## Not as drawn
- Move up and Move down on each row (keyboard, no script). No "Freebie" or "Ready-made form" tab yet.
- The tabs wrap on a phone: the picture runs them off the side, which every-page.spec refuses (GRD-AC31, 32, R12).
- "It works" is left out while no message came. "Set a redirect above…" is gone (`connect.nopage` is T34's).
- No picture: "The fields can't be read right now. Try again."; "Choose at least one field."; "The last message had no
  field named X or Y. A message without a required field is refused."; a form with no address; "It has no messages.";
  "Its 3 messages, and 2 that wait, go with it…".

## Red
- The visitor's list of refused fields, not built (the owner is looking at it): `TestARefusedMessageNames…`,
  `TestANameIsKept…`, `TestOnlyAnAcceptedMessage…`, fields.spec ACT-AC25. It goes into `VisitorPages.refuseFields`.
- After the review (rules): the log of a refused post says how many fields, no name (lead, 15:35), so
  `TestTheLogOfARefusedFieldHasNoAddress`, `TestTheLogHoldsNoWholeLongName` and the log part of
  `TestARefusedMessageNames…` are red: they ask for names in the line.
- A message that waits counts against the trap, so `hosted_fields_test.go:66` (trap `size`, `size=400` waits) is
  refused: it shows once the 422 list lets the test get that far.
- `TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview`: `form_sections.go` is not in `sensitive=`.
- Not ours: `TestWhatStripeTakesLongFor…`, `TestWhatIsNotedComesOverABiggerPlan`, `TestWhatWasThereBeforeCanNotBePutBack`,
  `TestSlow_ARoundThroughAThousandOnASlowDisk`.
- Close: pages.spec "form_edit.html" took 27 s of its 30.
- Joined with T32 (`base-t32`): `SaveBasics` and `SaveAfterSubmit` write the steps (`saveSetting`, `steps.go`).
  `TestTwoSectionsSavedAtOnceBothStand` is red: its other person writes `forms.email_to`, `redirect` and `webhook_*`,
  which only the version before reads now. It passes when that person writes their steps too.
