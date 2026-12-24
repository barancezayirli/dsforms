# T16 · every new page, by keyboard and without a script, and the words

No stubs, no skips. Most of it holds what is built, so it is green from the start and was seen to fail in a throwaway copy. What is red was found, see "Found".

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

The shared ways of a person (`signsUp`, `invites` and so on) moved from two specs to `support/people.ts`; no assertion changed.

## Found, and left red

1. Without a script Remove and Leave are done at once (`service-ways.spec.ts`). The epic says that it still asks; GRD-D19 of phase 1 says the opposite for Delete. Pick: a page of the server that asks, for these two.
2. An address of 60 letters pushes the page sideways: `role_no.html` at 320 and 390, `plan.html` for an admin at 320, 390 and 1280.
3. The same address breaks inside "example.com", not after its "@": account_state, invite, home, dashboard, form_detail, tokens, oauth_consent, a notice and the question in members. The function `breakable` is there and is not used in them.
4. An error that no field names: the role in `members_invite.html`, the forms in `access_fields.html` (an install too: "new token" and "consent", with mistakes).
5. `members.html` on a phone: the choice of a role is 40 px high, not 44; and the focus goes from Role up to Remove. The drawing `org.members.several-phone` has Remove above. Pick: Remove first in the page on a phone, or below the role; the owner decides.
6. `docs/operations.md` from line 179: organizations, members and plans in a guide of an install. Pick: a guide of its own, to which no guide of an install leads.

Seen once and not of this task: TestAVisitorWhileBackupsAreRestored, `/healthz` answered 503 on a busy computer; alone it passed three times.

## Seen to fail in a copy

The focus lost after a question; `current-password` at sign-up; a notice without its role; a sentence nobody sees; a state or a drawing taken off; "server log" on a page; "plan" on a page, in the help, an email and a tool of an install; a listed reason no longer met; "30 days"; a word in the HTML of an email alone; a column, an index and a filled column more; an index made at the second start.

## For the lead

- Drawn nowhere: 48 states, each with its picture in `planning/qa/phase-2/T16/`, named as the state; why is at `drawn: { not: … }` in `support/service-pages.ts`. Most are a known box or error on another page. New to the eye: the plan for an admin, what a member sees of an empty organization, an app that asks on a plan without agents, a role picked and not saved.
- Time: about 820 of 3,216 seconds of the browsers' work are new, so a third more than before: some 11 minutes on GitHub in place of 8, by proportion and not measured there. The 81 calls of `looksRight` now look at the same states a second time; taking them out of the walks gives much of it back. Pick: when this is green.
- T2-same stays a tool: it needs two commits to compare. What must hold for good is in the tests of phase 1, `pages.spec.ts` and `install_words_test.go`.
