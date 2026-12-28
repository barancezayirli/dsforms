# T38: the build, first part (everything but the pages)

Commits: aed72de8 (`internal/fields`), f5f8f677 (store, takeout), eca2db58 (submit), 4b53ccf9 (AGENTS.md §3, §8),
2abaab8e (a form that accepts any field asks nothing more), and the merge of `t38-tests-add` 12487dc1.

## What the pages can build on
- `fields.Rules{Any, List}`, `fields.Field{Name, Kind, Required}`, `fields.Kinds`, `fields.Most`, `fields.Label(name)`, `Rules.Judge`, `Rules.Files`.
- `store.FieldRules(form)` (errors where not whole), `store.SaveFields(form, rules, trap)`, `Form.Trap`, `Form.OnlyChosen`, `store.UsualTrap`.
- A write for each section (`internal/store/sections.go`): `SaveBasics`, `SaveStrictness`, `SaveAfterSubmit`. `UpdateForm` still serves
  today's one page (`internal/handler/forms.go`): when the sections are there, take it out with its test entries.
- `checkForm` says "This is not an email address." or, of several, "Type one email address.".

## Not built, though a save needs it (ACT-AC23, ACT-R13, design E43, E48)
- No check of what is chosen: `SaveFields` stores what it is given. Names twice, empty, with a line break, our own, the trap's,
  a 51st, an empty list; a trap named like a field. A pure function in `internal/fields`; the words are in `T38-tests.md`.
- No query for "which fields have accepted messages filled in" (the trap's name), nor for what the last message had (E49).

## Red
- One part of ACT-AC25, on purpose: the list of the fields on the 422 page (`TestARefusedMessageNames…`, `TestANameIsKept…`,
  `TestOnlyAnAcceptedMessage…`). With a list appended to the sentence, as a trial, they pass. Put it in
  `VisitorPages.refuseFields` (`internal/handler/submit_chosen.go`). The page's title "Check what you filled in" is not approved.
- The pages of the sections: the root tests that ask `/connect`, `/fields`, `/spam`, `/after` or "Send an email to" beside
  "Save changes"; in `internal/handler`, `TestATestMessageSaysHowItWent` and `TestAThresholdOfItsOwnIsOneOfTheChoices`.
- `TestTheSettingsOfAFormAreInSections` panics on the stub `FormSections` and ends the whole root run: `-skip` it until built.
- `TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview`: the stub `form_sections.go` is not in `sensitive=`.
- Not ours, red on 562d61cf too: `TestWhatStripeTakesLongFor…` (hosted), `TestSlow_ARoundThroughAThousandOnASlowDisk` (a time,
  on a computer with a load of 40 to 70).
