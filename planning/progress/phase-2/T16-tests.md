# T16 · every new page, by keyboard and without a script, and the words

No stubs, no skips. Most of it holds what is built, so it is green from the start and was seen to fail in a throwaway copy. What was red in the first round was found by it.

| Case | Held already | New |
|---|---|---|
| One list, 320 to 1280, light and dark, 60 letters | `looksRight` in the walks, with short names | `every-service-page.spec.ts` and `support/service-pages.ts`: every state on a service of its own. Fails by name for a sentence, a field that can be wrong, a title, an address, a template or a drawing that no state has |
| How a page is looked at | in `every-page.spec.ts` | `support/look.ts`, for an install and the service alike: one page load for all. Now also a finger's place at 320, the order of the focus, `support/said.ts` (errors tied to their field, notices told once, a sign beside the colour) |
| Without a script | each step alone (accounts, organizations, limits, roles, agents) | `service-ways.spec.ts`: the whole way of one person, in one go |
| Keyboard | the menu, on Escape | the same file: the menu and each hosted question, by Escape and by its button, the focus back. A new `data-confirm` without a row fails. `question.spec.ts`: the focus back for the questions of an install |
| Password manager | – | the kind of each field for an email or a password, by its label (`asksFor`) |
| Words of an install | five Go tests with parts of the list | `install_words_test.go`: emails, tools, commands, the log of a start, each guide that README leads to; `pages.spec.ts`: every state of every page |
| Words of the service | pages, tools, eight emails as text | the HTML of emails, the emails of the limits, every state on the list; the days of the quarantine are the plan's; each setting in `internal/config` is a word that is found |
| The upgrade | every row, the second start (rows) | TestAnUpgradeGainsOnlyWhatTheDesignNames: through the started program, with the indexes, each empty; a second start leaves the schema as it is |

## Second round (2026-12-24): the build judged, the look at the pictures, the strict review

What the first round found is built in 37e95fad. Red for the builder now, each with its point:

| Point | Test |
|---|---|
| Pictures: the roles beside what they can do; the choice of a role fills its line | `organizations.spec.ts`, "the members on a phone", two tests at 320 and 390 |
| I1, the question is never cut | `service-ways.spec.ts`, "the question is there in whole, at every width" |
| M1, a question never writes | TestAQuestionNeverWrites (`internal/hosted/again_test.go`) |
| M5, the tab is the question | TestThePageThatAsksIsNamedByItsQuestion |
| Leave pressed twice, or by a stranger | TestLeavingWhereOneIsNotLeadsWhereLeavingLeads, TestWhoeverIsRemovedDoesNothingMore |

Green already, and seen to fail in a copy: M2 (the words of each question are held to the states of `ask.html`), M3 ("Cancel" leads back, for both), M4 (the exception for the role is gone), the owners' addresses in `organization.html` (a state of its own), a browser without `requestSubmit`, a form in parts, a text cut in its height without a title (`cutInHeight`, in both walks), who may not do it is not asked, the yes is for who was named.

`/healthz` during a restore: the fault of the test. Its first requests had to open connections, and on a busy disk that alone can take longer than the two seconds of the check, restore or none; TestWhoReadsDuringARestoreNeedsNoNewConnection holds what a running server does. The test now begins with 16 connections, as that one.

## Seen to fail in a copy

The focus lost after a question; `current-password` at sign-up; a notice without its role; a sentence nobody sees; a state or a drawing taken off; "server log" on a page; "plan" on a page, in the help, an email and a tool of an install; a listed reason no longer met; "30 days"; a word in the HTML of an email alone; a column, an index and a filled column more; an index made at the second start.

## For the lead

- Drawn nowhere: 48 states, each with its picture in `planning/qa/phase-2/T16/`, named as the state; why is at `drawn: { not: … }` in `support/service-pages.ts`. Most are a known box or error on another page. New to the eye: the plan for an admin, what a member sees of an empty organization, an app that asks on a plan without agents, a role picked and not saved.
- Time: 77 of the 81 calls of `looksRight` are out, each after the walk had named its state for all five kinds of fault; four stay, whose state is not on its list. The six specs, before and after in turns on one busy computer: 322 and 353 seconds of the browsers, then 226 and 235. That is a third of them and about 100 seconds in all, less than hoped here before.
- T2-same stays a tool: it needs two commits to compare. What must hold for good is in the tests of phase 1, `pages.spec.ts` and `install_words_test.go`.
