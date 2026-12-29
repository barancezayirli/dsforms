# T34 build

Commits: 013de350, 0e883923 (built); 3d338b7c (the fix round: L1, R1 to R8, J1 to J3); ac434cb8 (base-w5 merged).

## Red on the merged tree
Expected: hosted_addresses `internal/handler/form_step_edit.go tryMail` needs its row (the judge adds it).
Others have: part "stops" (AGENTS.md, look_test), `.list-people th[class]`, confirm_owed.go in hosted_addresses, OweTried.
Red on origin/phase-4/base-w5 alone, and on no list given to this build:
- TestOnAnInstallEverybodyDoesEverything: no page leads to .../runs/{runID}/again.
- TestALineOfTheLogNamesWhatWasFound: nothing is of the kind "<leave>" (hosted_apart_test.go).
A clash of the two branches' tests (no test was changed):
- e2e/happened.spec.ts:88 `tabsTo(page, 'Try again')` fails: e2e/support/parts.ts (T34) reads aria-label first,
  and the button's is "Try again: Webhook". `/^Try again/` would hold.
A list without an entry:
- e2e/support/pages.ts: a state for parts.html that shows "failing".

## Seen once
TestAProgramThatDoesNotSayWhoMayDoWhatAllowsNothing failed once under load: the worker sent three seeded runs
while the test looked. It passed alone and in the runs after.

## Decisions
- Undrawn words are all in internal/handler/form_step_words.go.
- Basics posts `shown`; the store compares in the write (`SaveBasicsSeen`). A save without it is as before.
- The step's button says what Basics would say: "Send the link", or "Send the link again" once one is out.
- The part `step` is the whole row (templates/parts.html), so the home page's numbered steps are `.walk-step`.
- A test of an address refuses at the field only what is inside by itself (hosted.go `judgeBy`).
- No `connection` part: nothing here uses one.

## Not run
The whole root package and internal/hosted, -race, long tests; every-service-page since the merge (41 passed
before it); browser specs other than steps, every-page, pages, question, after, happened, settings, forms.
