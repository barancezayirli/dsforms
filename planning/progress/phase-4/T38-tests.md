# T38: the tests, before the build

Commits with `Tests: T38`: 8cbd0091 (kinds), b34d141b (store, copies), b9df0f83 (submit), 263aa72b (pages), 6c69b862 (older tests, service), and this one (browser).
All new tests are red at a stub, a missing page or a missing column. A rough build in a throwaway copy made them green, but for the looks (below). 18 faults put in it were all caught.

## Stubs to build
`internal/fields/fields.go` (`Judge`, `Label`), `internal/store/fields.go` (`FieldRules`, `SaveFields`), `Form.Trap`, `internal/handler/form_sections.go` (`FormSections`).
Also yours: a store write for each section, added with every new Store method to the lists of `internal/store/failing_test.go`; `testdata/schema-*.txt` made anew.

## Where the tests are
- ACT-AC24, 25, 26: `internal/fields/fields_test.go`, `form_fields_post_test.go`, `hosted_fields_test.go`. ACT-AC23: `form_fields_page_test.go`, `internal/store/fields_test.go`.
- ACT-AC52, the code to copy, Connect: `form_sections_test.go`. Browser: `e2e/fields.spec.ts`, and the lists `support/{pages,actions,today}.ts`.
- One driver: `form_fields_support_test.go`; in the browser `choose` (`support/made.ts`) and `standInOrder` (`support/parts.ts`).

## What a build has to answer to (default)
- Sections: `/edit` Basics (the old link; a new form leads there), `/connect`, `/fields`, `/spam`, `/after` (landing page, chat, "Test webhook" until T34). A save posts to its own page,
  answers 302 to it with "Saved.", and ignores what belongs to another. Freebie and Ready-made form come with T41 and T39. Links to the code go to `/connect`.
- `/fields` takes `accept`=any|list, `row`=<key> in order, `name-`, `kind-`, `required-<key>`, `trap`; `do`=add, up-, down-, remove-<key> gives the page again and saves nothing.
  Labels: "Field", "Kind", "Required", "Remove …", "Move up …", "Move down …". Rows are always in the HTML, and hidden while "any" is on, also without a script.
- Scripts: `data-sorted-rows`, `data-sorted-handle`, `data-unsaved` (the browser asks before typed words are lost).
- Columns `form_fields.form_id, place, name, kind, required`; a zero `Rules` accepts nothing. Fields that can't be read: 503 and "try again", nothing kept.
- Values are kept as typed; two spellings are refused even when equal; the trap is matched exactly. A trap name is barred by accepted messages that filled it, not by held ones.
- Words that are not drawn: "Type a name.", "A name has to be one line.", "The form uses this name itself.", "This is the name of the trap field.", "A form can have 50 fields.",
  "Choose at least one field.", "Real messages have a field with this name.", and those of the 422 (`form_fields_support_test.go:41`).
- A hosted form's first strictness stays "Default · N"; an install has the drawn "As for every form". The question before deleting keeps its sentence of today; only the card has the drawn one.
- A notify address that is none reads "This is not an email address.", and several "Type one email address.", in Basics and for a new form (one `checkForm`).
- "Accept any field" is saved with mistakes in the rows too, and the stored list stays; a mistake in the trap is still refused.
- The icon buttons of a row are 44 px high and wide on a phone, and an error has its sign (`every-page.spec.ts`): the rough build failed this, so these states are not proven green.

## Not tested
- "No step" of a refused post: there are no steps before T32. The title of the 422 page is not pinned, until the owner has said yes.
- The whole root suite and the browser specs that name no form page were not run. The page of the 422 has no picture: the owner sees it first.

## Where T32 meets this at the merge
`internal/handler/submit.go:104` (`SubmitStore`) and `:184` (`Handle`), `internal/store/forms.go` (`formColumns`), `schema.go`, `replace.go`, and the lists in
`internal/cli/box_test.go`, `internal/takeout/*_test.go`, `internal/store/schema_test.go`.
