# T56 · tests: the whole way, with a real agent

No red test: all of AC18 passed as soon as it was written. Each new test was shown red by a break in a copy.

## AC18
- The whole way without an agent, on an install and hosted: `TestAFormWithTagsGoesTheWholeWay` (whole_tags_test.go).
- An update: `TestAnUpdateFromBeforeTheTagsChangesNothing` (whole_before_test.go), from the schemas of phase 4 in
  testdata/phase-4 (dumped from the program of c7f19286). From 1.3.0 `TestNoOldMessageIsToldAnew` now has steps for a
  tag and tags on every message; `TestEveryRowIsKept` knows the three new columns of forms.
- Stopped at random, with tags given by an agent, a person, both at once, taken off, given again:
  `TestAnInstallIsStoppedAtRandom`, `TestTheServiceIsStoppedAtRandom`, and the long `TestSlow_` ones.
- No word about plans: `TestNothingThatAFormDoesSpeaksOfTheService` has tags, what waits, the filter pages, a token
  that tags, the three skills, and agents on and off.

## Breaks, each in a copy
| Break | Red |
|---|---|
| a step for a tag also runs for older messages | TestNoOldMessageIsToldAnew, TestAnUpdate... |
| a tag given again runs a step that is done | TestAFormWithTags..., TestAnInstallIsStopped... |
| a step that waits runs | TestAnInstallIsStopped... |
| a tag of a person starts nothing | TestAnInstallIsStopped... |
| a run for a tag that was cut off is not taken up again | TestAnInstallIsStopped..., its TestSlow_ one, and four tests of internal/store |
| the update has old steps wait, or gives old tokens the permission to tag | TestAnUpdate... |
| old forms are said to have had messages | TestEveryRowIsKept |
| a word about a plan in the filter, in what waits, in a skill | TestNothingThatAFormDoes... |

## The runs with a real agent
- e2e/support/agentruns: what is made up, what the person says, and the judge, with its own tests on good and bad runs.
  `go run ./e2e/support/agentruns/run -keep planning/qa/phase-5/t56 -model sonnet -times 3`, and `-model haiku`; one
  skill with `-job` (spam-that-learns, sort-by-intent, build-a-form, build-a-form-vague).
- It exits with an error when the judge names anything. Whether reasons are good, and whether a vague wish got one
  question back, the database can't tell: a person reads that in the file.
- Tried with sort-by-intent and sonnet. The first try had ids such as "order-1", which told the agent the answer: ids
  tell nothing now, and a test holds that. The second try: nothing wrong. Neither counts, and neither is kept.
- The other jobs were run through with a stand-in for the agent.

## To know
- A step added in the same second as a message runs for it when it is tagged: times are whole seconds.
- A test may look at a database, or sleep, in the callbacks of dbfail and of `life`: `dbfail.Turn` has the others wait.
- `try_block_rule` says when the filter counts a word by itself (`screen.CountsAlready`): found by a real agent.
