# T34 build

Commits: 013de350, 0e883923 (built); 3d338b7c (fix round 1); ac434cb8 (base-w5 merged); then t34-judge2 merged
and the second round.

## Second round (R4, N1, N2, N3, L2)
- R4: `within` (internal/handler/owed.go) ends both kinds of sender; main.go asserts that an install's is one.
- N1, N2: the sentence names the stored address (forms_saves.go `addressMeanwhile`).
- N3: no link is asked for unless the address was saved.
- L2: the page takes "We sent a link to x." out of what is said once, where the box knows the link failed.

## A test that fails about half the time on its own
TestThePageSaysOneThingOfALinkThatWasRefused: hosted_notify_test.go:866 opens the step's page without
`w.settled()`, so the button can still read "Send the link again". With the wait, 12 of 12 pass (tried on a
copy, put back).

## Decisions
- Undrawn words are all in internal/handler/form_step_words.go.
- Basics posts `shown`; the store compares in the write (`SaveBasicsSeen`). A save without it is as before.
- The step's button says what Basics would say: "Send the link", or "Send the link again" once one is out.
- The part `step` is the whole row (templates/parts.html), so the home page's numbered steps are `.walk-step`.
- A test of an address refuses at the field only what is inside by itself (hosted.go `judgeBy`).
- No `connection` part: nothing here uses one.

## Run in the second round
The tests of form_steps, form_sections, hosted_form_steps, hosted_notify, hosted_emails, email_place_guard,
hosted_addresses and internal/handler's try_chat, consent, templates, name, steps; vet; fmt-check.

## Not run
The whole root package and internal/hosted, -race, long tests, the browser specs since the merge of
t34-judge2. Reds named after the first round were not looked at again.
